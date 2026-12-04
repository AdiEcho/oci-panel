import { post } from './http'

/** 引导卷备份（Boot Volume Backup）。 */
export interface BootVolumeBackupInfo {
  id: string
  displayName: string
  lifecycleState: string
  type: string
  sourceType: string
  bootVolumeId: string
  compartmentId: string
  sourceBackupId?: string
  sizeInGBs: number
  uniqueSizeInGBs: number
  timeCreated?: string
  expirationTime?: string
}

export const backupApi = {
  list: (req: { configId: string; bootVolumeId?: string }) => post<BootVolumeBackupInfo[]>('/oci/backup/list', req),
  create: (req: { configId: string; bootVolumeId: string; displayName?: string; type?: string }) =>
    post<BootVolumeBackupInfo>('/oci/backup/create', req),
  delete: (req: { configId: string; backupId: string }) => post('/oci/backup/delete', req),
  restore: (req: { configId: string; backupId: string; displayName?: string; availabilityDomain?: string }) =>
    post('/oci/backup/restore', req)
}
