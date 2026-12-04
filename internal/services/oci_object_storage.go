package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/adiecho/oci-panel/internal/models"
	"github.com/oracle/oci-go-sdk/v65/common"
	"github.com/oracle/oci-go-sdk/v65/objectstorage"
)

// oci_object_storage.go — 对象存储：桶列表/创建/删除、对象列表/上传/删除、临时下载链接。

const (
	objectListFields = "name,size,etag,timeCreated,timeModified,storageTier,archivalState"
	maxListedObjects = 2000
	downloadURLTTL   = time.Hour
)

func (s *OCIService) objectStorageNamespace(ctx context.Context, user *models.OciUser) (string, error) {
	client, err := s.GetObjectStorageClient(user)
	if err != nil {
		return "", fmt.Errorf("获取对象存储客户端失败: %w", err)
	}
	resp, err := client.GetNamespace(ctx, objectstorage.GetNamespaceRequest{})
	if err != nil {
		return "", fmt.Errorf("获取对象存储命名空间失败: %w", err)
	}
	if resp.Value == nil || *resp.Value == "" {
		return "", fmt.Errorf("对象存储命名空间为空")
	}
	return *resp.Value, nil
}

func bucketInfo(bucket objectstorage.Bucket) models.ObjectStorageBucketInfo {
	info := models.ObjectStorageBucketInfo{
		Name:             stringValue(bucket.Name),
		Namespace:        stringValue(bucket.Namespace),
		CompartmentID:    stringValue(bucket.CompartmentId),
		PublicAccessType: string(bucket.PublicAccessType),
		StorageTier:      string(bucket.StorageTier),
	}
	if bucket.TimeCreated != nil {
		info.TimeCreated = bucket.TimeCreated.Format("2006-01-02 15:04:05")
	}
	if bucket.ApproximateCount != nil {
		info.ApproximateCount = *bucket.ApproximateCount
	}
	if bucket.ApproximateSize != nil {
		info.ApproximateSize = *bucket.ApproximateSize
	}
	return info
}

// ListObjectStorageBuckets 列出桶及其层级/访问类型（ListBuckets 概要缺少这些字段，逐个 GetBucket 补齐）。
func (s *OCIService) ListObjectStorageBuckets(ctx context.Context, user *models.OciUser) ([]models.ObjectStorageBucketInfo, error) {
	client, err := s.GetObjectStorageClient(user)
	if err != nil {
		return nil, fmt.Errorf("获取对象存储客户端失败: %w", err)
	}
	namespace, err := s.objectStorageNamespace(ctx, user)
	if err != nil {
		return nil, err
	}
	compartmentID := user.OciTenantID

	buckets, err := paginate(func(page *string) ([]objectstorage.BucketSummary, *string, error) {
		resp, err := client.ListBuckets(ctx, objectstorage.ListBucketsRequest{
			NamespaceName: &namespace,
			CompartmentId: &compartmentID,
			Page:          page,
		})
		if err != nil {
			return nil, nil, err
		}
		return resp.Items, resp.OpcNextPage, nil
	})
	if err != nil {
		return nil, fmt.Errorf("获取存储桶列表失败: %w", err)
	}

	result := make([]models.ObjectStorageBucketInfo, len(buckets))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, summary := range buckets {
		name := stringValue(summary.Name)
		result[i] = models.ObjectStorageBucketInfo{
			Name:          name,
			Namespace:     stringValue(summary.Namespace),
			CompartmentID: stringValue(summary.CompartmentId),
		}
		if summary.TimeCreated != nil {
			result[i].TimeCreated = summary.TimeCreated.Format("2006-01-02 15:04:05")
		}
		if name == "" {
			continue
		}
		wg.Add(1)
		go func(idx int, bucketName string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			resp, err := client.GetBucket(ctx, objectstorage.GetBucketRequest{
				NamespaceName: &namespace,
				BucketName:    &bucketName,
			})
			if err != nil {
				return
			}
			result[idx] = bucketInfo(resp.Bucket)
		}(i, name)
	}
	wg.Wait()
	return result, nil
}

// CreateObjectStorageBucket 创建存储桶。publicAccessType 支持 NoPublicAccess / ObjectRead / ObjectReadWithoutList。
func (s *OCIService) CreateObjectStorageBucket(ctx context.Context, user *models.OciUser, name, storageTier, publicAccessType string) (models.ObjectStorageBucketInfo, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return models.ObjectStorageBucketInfo{}, fmt.Errorf("存储桶名称不能为空")
	}
	namespace, err := s.objectStorageNamespace(ctx, user)
	if err != nil {
		return models.ObjectStorageBucketInfo{}, err
	}
	client, err := s.GetObjectStorageClient(user)
	if err != nil {
		return models.ObjectStorageBucketInfo{}, fmt.Errorf("获取对象存储客户端失败: %w", err)
	}
	compartmentID := user.OciTenantID
	details := objectstorage.CreateBucketDetails{
		Name:          &name,
		CompartmentId: &compartmentID,
	}
	switch strings.ToLower(strings.TrimSpace(storageTier)) {
	case "archive":
		details.StorageTier = objectstorage.CreateBucketDetailsStorageTierArchive
	default:
		details.StorageTier = objectstorage.CreateBucketDetailsStorageTierStandard
	}
	switch strings.ToLower(strings.TrimSpace(publicAccessType)) {
	case "objectread":
		details.PublicAccessType = objectstorage.CreateBucketDetailsPublicAccessTypeObjectread
	case "objectreadwithoutlist":
		details.PublicAccessType = objectstorage.CreateBucketDetailsPublicAccessTypeObjectreadwithoutlist
	default:
		details.PublicAccessType = objectstorage.CreateBucketDetailsPublicAccessTypeNopublicaccess
	}

	resp, err := client.CreateBucket(ctx, objectstorage.CreateBucketRequest{
		NamespaceName:       &namespace,
		CreateBucketDetails: details,
	})
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) {
			return models.ObjectStorageBucketInfo{}, fmt.Errorf("创建存储桶失败: %s", svcErr.GetMessage())
		}
		return models.ObjectStorageBucketInfo{}, fmt.Errorf("创建存储桶失败: %w", err)
	}
	return bucketInfo(resp.Bucket), nil
}

// DeleteObjectStorageBucket 删除空存储桶；非空桶由 OCI 返回 409。
func (s *OCIService) DeleteObjectStorageBucket(ctx context.Context, user *models.OciUser, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("存储桶名称不能为空")
	}
	namespace, err := s.objectStorageNamespace(ctx, user)
	if err != nil {
		return err
	}
	client, err := s.GetObjectStorageClient(user)
	if err != nil {
		return fmt.Errorf("获取对象存储客户端失败: %w", err)
	}
	_, err = client.DeleteBucket(ctx, objectstorage.DeleteBucketRequest{
		NamespaceName: &namespace,
		BucketName:    &name,
	})
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) && svcErr.GetHTTPStatusCode() == 409 {
			return fmt.Errorf("存储桶非空，请先删除其中的对象: %s", svcErr.GetMessage())
		}
		return fmt.Errorf("删除存储桶失败: %w", err)
	}
	return nil
}

// ListObjectStorageObjects 列出桶内对象（最多 2000 个，按名称字典序）。
func (s *OCIService) ListObjectStorageObjects(ctx context.Context, user *models.OciUser, bucketName, prefix string) ([]models.ObjectStorageObjectInfo, error) {
	bucketName = strings.TrimSpace(bucketName)
	if bucketName == "" {
		return nil, fmt.Errorf("存储桶名称不能为空")
	}
	namespace, err := s.objectStorageNamespace(ctx, user)
	if err != nil {
		return nil, err
	}
	client, err := s.GetObjectStorageClient(user)
	if err != nil {
		return nil, fmt.Errorf("获取对象存储客户端失败: %w", err)
	}
	fields := objectListFields
	result := make([]models.ObjectStorageObjectInfo, 0)
	var start *string
	for len(result) < maxListedObjects {
		req := objectstorage.ListObjectsRequest{
			NamespaceName: &namespace,
			BucketName:    &bucketName,
			Fields:        &fields,
		}
		if strings.TrimSpace(prefix) != "" {
			req.Prefix = &prefix
		}
		if start != nil {
			req.Start = start
		}
		resp, err := client.ListObjects(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("获取对象列表失败: %w", err)
		}
		for _, item := range resp.Objects {
			info := models.ObjectStorageObjectInfo{
				Name:          stringValue(item.Name),
				ETag:          stringValue(item.Etag),
				StorageTier:   string(item.StorageTier),
				ArchivalState: string(item.ArchivalState),
			}
			if item.Size != nil {
				info.Size = *item.Size
			}
			if item.TimeCreated != nil {
				info.TimeCreated = item.TimeCreated.Format("2006-01-02 15:04:05")
			}
			if item.TimeModified != nil {
				info.TimeModified = item.TimeModified.Format("2006-01-02 15:04:05")
			}
			result = append(result, info)
			if len(result) >= maxListedObjects {
				break
			}
		}
		if resp.NextStartWith == nil || *resp.NextStartWith == "" || len(resp.Objects) == 0 {
			break
		}
		start = resp.NextStartWith
	}
	return result, nil
}

// UploadObjectStorageObject 以流式 PutObject 上传对象。
func (s *OCIService) UploadObjectStorageObject(ctx context.Context, user *models.OciUser, bucketName, objectName string, size int64, body io.Reader) (models.ObjectStorageObjectInfo, error) {
	bucketName = strings.TrimSpace(bucketName)
	objectName = strings.TrimLeft(strings.TrimSpace(objectName), "/")
	if bucketName == "" {
		return models.ObjectStorageObjectInfo{}, fmt.Errorf("存储桶名称不能为空")
	}
	if objectName == "" {
		return models.ObjectStorageObjectInfo{}, fmt.Errorf("对象名称不能为空")
	}
	namespace, err := s.objectStorageNamespace(ctx, user)
	if err != nil {
		return models.ObjectStorageObjectInfo{}, err
	}
	client, err := s.GetObjectStorageClient(user)
	if err != nil {
		return models.ObjectStorageObjectInfo{}, fmt.Errorf("获取对象存储客户端失败: %w", err)
	}
	resp, err := client.PutObject(ctx, objectstorage.PutObjectRequest{
		NamespaceName: &namespace,
		BucketName:    &bucketName,
		ObjectName:    &objectName,
		ContentLength: &size,
		PutObjectBody: io.NopCloser(body),
	})
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) {
			return models.ObjectStorageObjectInfo{}, fmt.Errorf("上传对象失败: %s", svcErr.GetMessage())
		}
		return models.ObjectStorageObjectInfo{}, fmt.Errorf("上传对象失败: %w", err)
	}

	info := models.ObjectStorageObjectInfo{
		Name: objectName,
		Size: size,
		ETag: stringValue(resp.ETag),
	}
	if resp.LastModified != nil {
		info.TimeModified = resp.LastModified.Format("2006-01-02 15:04:05")
	}
	return info, nil
}

// DeleteObjectStorageObject 删除对象。
func (s *OCIService) DeleteObjectStorageObject(ctx context.Context, user *models.OciUser, bucketName, objectName string) error {
	bucketName = strings.TrimSpace(bucketName)
	objectName = strings.TrimLeft(strings.TrimSpace(objectName), "/")
	if bucketName == "" || objectName == "" {
		return fmt.Errorf("存储桶和对象名称不能为空")
	}
	namespace, err := s.objectStorageNamespace(ctx, user)
	if err != nil {
		return err
	}
	client, err := s.GetObjectStorageClient(user)
	if err != nil {
		return fmt.Errorf("获取对象存储客户端失败: %w", err)
	}
	_, err = client.DeleteObject(ctx, objectstorage.DeleteObjectRequest{
		NamespaceName: &namespace,
		BucketName:    &bucketName,
		ObjectName:    &objectName,
	})
	if err != nil {
		return fmt.Errorf("删除对象失败: %w", err)
	}
	return nil
}

// CreateObjectDownloadURL 生成 1 小时有效的预认证下载链接。
func (s *OCIService) CreateObjectDownloadURL(ctx context.Context, user *models.OciUser, bucketName, objectName string) (string, time.Time, error) {
	bucketName = strings.TrimSpace(bucketName)
	objectName = strings.TrimLeft(strings.TrimSpace(objectName), "/")
	if bucketName == "" || objectName == "" {
		return "", time.Time{}, fmt.Errorf("存储桶和对象名称不能为空")
	}
	namespace, err := s.objectStorageNamespace(ctx, user)
	if err != nil {
		return "", time.Time{}, err
	}
	client, err := s.GetObjectStorageClient(user)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("获取对象存储客户端失败: %w", err)
	}
	expires := time.Now().Add(downloadURLTTL)
	parName := "oci-panel-download-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	resp, err := client.CreatePreauthenticatedRequest(ctx, objectstorage.CreatePreauthenticatedRequestRequest{
		NamespaceName: &namespace,
		BucketName:    &bucketName,
		CreatePreauthenticatedRequestDetails: objectstorage.CreatePreauthenticatedRequestDetails{
			Name:        &parName,
			AccessType:  objectstorage.CreatePreauthenticatedRequestDetailsAccessTypeObjectread,
			TimeExpires: &common.SDKTime{Time: expires},
			ObjectName:  &objectName,
		},
	})
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) {
			return "", time.Time{}, fmt.Errorf("生成下载链接失败: %s", svcErr.GetMessage())
		}
		return "", time.Time{}, fmt.Errorf("生成下载链接失败: %w", err)
	}
	uri := stringValue(resp.PreauthenticatedRequest.FullPath)
	if uri == "" {
		uri = stringValue(resp.PreauthenticatedRequest.AccessUri)
	}
	if uri == "" {
		return "", time.Time{}, fmt.Errorf("生成下载链接失败: 返回的访问地址为空")
	}
	if !strings.HasPrefix(uri, "http") {
		region := strings.TrimSpace(user.OciRegion)
		if region == "" {
			return "", time.Time{}, fmt.Errorf("生成下载链接失败: 配置缺少区域")
		}
		uri = "https://objectstorage." + region + ".oraclecloud.com" + uri
	}
	return uri, expires, nil
}
