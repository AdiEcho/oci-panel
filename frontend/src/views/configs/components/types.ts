import type { TenantInfo, VCNInfo, VolumeInfo } from '@/api/oci'

/** 租户用户列表项（后端补充字段，前端按需使用）。 */
export interface TenantUser {
  id: string
  name: string
  email?: string
  isMfaActivated?: boolean
  emailVerified?: boolean
  state?: string
  createTime?: string
  lastSuccessfulLoginTime?: string
}

/** 租户详情（ociApi.tenantInfo 返回的宽松字段在此收窄为前端实际读取的字段）。 */
export interface TenantDetails extends TenantInfo {
  homeRegionKey?: string
  createTime?: string
  passwordExpiresAfter?: number
  regions?: string[]
  userList?: TenantUser[]
}

/** 引导卷详情（ociApi.detailsVolumes 返回的宽松字段）。 */
export interface VolumeDetails extends VolumeInfo {
  attached?: boolean
  state?: string
  sizeInGBs?: number
  vpusPerGB?: number
  instanceId?: string
  instanceName?: string
  availabilityDomain?: string
}

/** VCN 详情（ociApi.detailsVCNs 返回的宽松字段）。 */
export interface VcnDetails extends VCNInfo {
  state?: string
}

export type BadgeTone = 'neutral' | 'success' | 'warning' | 'danger' | 'info' | 'signal'
