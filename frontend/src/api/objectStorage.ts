import { post } from './http'

/** 对象存储桶与对象。 */
export interface ObjectStorageBucketInfo {
  name: string
  namespace: string
  compartmentId: string
  publicAccessType: string
  storageTier: string
  timeCreated?: string
  approximateCount: number
  approximateSize: number
}

export interface ObjectStorageObjectInfo {
  name: string
  size: number
  etag: string
  storageTier: string
  archivalState: string
  timeCreated?: string
  timeModified?: string
}

export const objectStorageApi = {
  buckets: (configId: string) => post<ObjectStorageBucketInfo[]>('/oci/objectStorage/buckets', { configId }),
  createBucket: (req: {
    configId: string
    name: string
    storageTier?: string
    publicAccessType?: string
  }) => post<ObjectStorageBucketInfo>('/oci/objectStorage/bucket/create', req),
  deleteBucket: (req: { configId: string; name: string }) => post('/oci/objectStorage/bucket/delete', req),
  objects: (req: { configId: string; bucketName: string; prefix?: string }) =>
    post<ObjectStorageObjectInfo[]>('/oci/objectStorage/objects', req),
  upload: (form: FormData) =>
    post<ObjectStorageObjectInfo>('/oci/objectStorage/object/upload', form, {
      headers: { 'Content-Type': 'multipart/form-data' }
    }),
  deleteObject: (req: { configId: string; bucketName: string; objectName: string }) =>
    post('/oci/objectStorage/object/delete', req),
  downloadUrl: (req: { configId: string; bucketName: string; objectName: string }) =>
    post<{ url: string; expires: string }>('/oci/objectStorage/object/downloadUrl', req)
}
