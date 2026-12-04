import { post } from './http'

/** MySQL HeatWave DB System 与集群。 */
export interface MysqlEndpointInfo {
  ipAddress: string
  hostname: string
  port: number
  portX: number
  status: string
  resourceType: string
}

export interface MysqlHeatWaveClusterInfo {
  shapeName: string
  clusterSize: number
  lifecycleState: string
  isLakehouseEnabled: boolean
  timeCreated?: string
  timeUpdated?: string
}

export interface MysqlDbSystemInfo {
  id: string
  displayName: string
  compartmentId: string
  lifecycleState: string
  mysqlVersion: string
  shapeName: string
  availabilityDomain: string
  subnetId: string
  description: string
  dataStorageSizeInGBs: number
  isHighlyAvailable: boolean
  isHeatWaveClusterAttached: boolean
  heatWaveCluster?: MysqlHeatWaveClusterInfo
  endpoints: MysqlEndpointInfo[]
  timeCreated?: string
  timeUpdated?: string
}

export interface MysqlShapeInfo {
  name: string
  cpuCoreCount: number
  memorySizeInGBs: number
  isSupportedFor: string[]
  supportsHeatWave: boolean
}

export type MysqlAction = 'START' | 'STOP' | 'RESTART'

export const mysqlApi = {
  systems: (configId: string) => post<MysqlDbSystemInfo[]>('/oci/mysql/systems', { configId }),
  shapes: (req: { configId: string; availabilityDomain?: string }) =>
    post<MysqlShapeInfo[]>('/oci/mysql/shapes', req),
  availabilityDomains: (configId: string) =>
    post<string[]>('/oci/mysql/availabilityDomains', { configId }),
  create: (req: {
    configId: string
    displayName?: string
    description?: string
    shapeName: string
    subnetId: string
    availabilityDomain?: string
    adminUsername: string
    adminPassword: string
    dataStorageSizeInGBs?: number
    isHighlyAvailable?: boolean
    mysqlVersion?: string
  }) => post<MysqlDbSystemInfo>('/oci/mysql/create', req),
  action: (req: { configId: string; dbSystemId: string; action: MysqlAction }) =>
    post('/oci/mysql/action', req),
  remove: (req: { configId: string; dbSystemId: string }) => post('/oci/mysql/delete', req),
  addHeatWave: (req: {
    configId: string
    dbSystemId: string
    shapeName: string
    clusterSize: number
    isLakehouseEnabled?: boolean
  }) => post('/oci/mysql/heatwave/add', req),
  deleteHeatWave: (req: { configId: string; dbSystemId: string }) =>
    post('/oci/mysql/heatwave/delete', req),
  heatWaveAction: (req: { configId: string; dbSystemId: string; action: MysqlAction }) =>
    post('/oci/mysql/heatwave/action', req)
}
