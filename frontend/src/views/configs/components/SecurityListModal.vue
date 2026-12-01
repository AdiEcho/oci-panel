<script setup lang="ts">
import { ref, reactive, computed, watch } from 'vue'
import { Loader2, Shield, Plus, Unlock, Trash2 } from '@lucide/vue'
import { vcnApi, type AddSecurityRuleReq, type SecurityListData, type SecurityRule } from '@/api'
import { toast } from '@/composables/useToast'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { Table, TableHeader, TableBody, TableRow, TableHead, TableCell } from '@/components/ui/table'
import { Modal } from '@/components/ui/modal'

interface VCN {
  id: string
  displayName: string
}

const props = defineProps<{
  open: boolean
  vcn: VCN | null
  userId: string
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  refresh: []
}>()

const loading = ref(false)
const releasing = ref(false)
const deleting = ref(false)
const addingRule = ref(false)
const showAddRuleModal = ref(false)

const securityList = ref<SecurityListData | null>(null)

const addRuleForm = reactive({
  isIngress: true,
  protocol: 'all',
  cidr: '0.0.0.0/0',
  portMin: 1,
  portMax: 65535,
  description: ''
})

watch(
  () => props.open,
  async open => {
    if (open) {
      await loadSecurityList()
    }
  }
)

const close = () => emit('update:open', false)

// 安全列表所有操作都必须绑定具体 VCN，后端 vcnId 为必填；缺失时提示并中止，避免静默发出无效请求。
const requireVcn = (): VCN | null => {
  if (!props.vcn?.id) {
    toast.warning('未选择 VCN，请先关闭弹窗并从 VCN 列表重新打开安全列表')
    return null
  }
  return props.vcn
}

const loadSecurityList = async () => {
  const vcn = requireVcn()
  if (!vcn) return
  loading.value = true
  try {
    const response = await vcnApi.securityList({
      configId: props.userId,
      vcnId: vcn.id
    })
    securityList.value = response.data
  } catch (error: any) {
    toast.error(error.message || '获取安全列表失败')
  } finally {
    loading.value = false
  }
}

const formatPortRange = (rule: SecurityRule) => {
  if (rule.protocolName === '所有协议' || rule.protocolName === 'all') return '所有'
  if (rule.protocolName === 'ICMP' || rule.protocolName === 'ICMPv6') {
    if (rule.icmpType !== undefined && rule.icmpType !== null) {
      return `Type: ${rule.icmpType}${
        rule.icmpCode !== undefined && rule.icmpCode !== null ? ', Code: ' + rule.icmpCode : ''
      }`
    }
    return '所有'
  }
  // 后端字段为 portRangeMin/portRangeMax，旧字段 portMin/portMax 仅作兼容回退
  const portMin = rule.portRangeMin ?? rule.portMin
  const portMax = rule.portRangeMax ?? rule.portMax
  if (portMin && portMax) {
    if (portMin === portMax) return String(portMin)
    return `${portMin}-${portMax}`
  }
  return '所有'
}

const openAddRuleForm = (type: 'ingress' | 'egress') => {
  if (!requireVcn()) return
  addRuleForm.isIngress = type === 'ingress'
  addRuleForm.protocol = 'all'
  addRuleForm.cidr = '0.0.0.0/0'
  addRuleForm.portMin = 1
  addRuleForm.portMax = 65535
  addRuleForm.description = ''
  showAddRuleModal.value = true
}

// 端口 1-65535 等价于放开所有端口，按「所有协议」提交，避免只放行 TCP。
// v-model.number 清空后得到 ""，必须先显式转数字，不能依赖隐式比较。
const toPortNumber = (value: unknown): number => {
  if (typeof value === 'string' && value.trim() === '') return Number.NaN
  return Number(value)
}
const portMinValue = computed(() => toPortNumber(addRuleForm.portMin))
const portMaxValue = computed(() => toPortNumber(addRuleForm.portMax))
const isValidPort = (value: number) => Number.isInteger(value) && value >= 1 && value <= 65535
const allPortsSelected = computed(
  () =>
    (addRuleForm.protocol === '6' || addRuleForm.protocol === '17') &&
    portMinValue.value === 1 &&
    portMaxValue.value === 65535
)

const submitAddRule = async () => {
  if (!addRuleForm.cidr) {
    toast.warning('请输入CIDR地址')
    return
  }
  const usesPorts = addRuleForm.protocol === '6' || addRuleForm.protocol === '17'
  const portMin = portMinValue.value
  const portMax = portMaxValue.value
  if (usesPorts && !allPortsSelected.value && (!isValidPort(portMin) || !isValidPort(portMax) || portMin > portMax)) {
    toast.warning('端口范围无效：请输入 1-65535 的整数，且最小端口不能大于最大端口')
    return
  }
  const vcn = requireVcn()
  if (!vcn) return
  addingRule.value = true
  try {
    const protocol = allPortsSelected.value ? 'all' : addRuleForm.protocol
    const params: AddSecurityRuleReq = {
      configId: props.userId,
      vcnId: vcn.id,
      isIngress: addRuleForm.isIngress,
      protocol,
      description: addRuleForm.description || undefined
    }
    if (protocol === '6' || protocol === '17') {
      params.portMin = portMin
      params.portMax = portMax
    }
    if (addRuleForm.isIngress) {
      params.source = addRuleForm.cidr
    } else {
      params.destination = addRuleForm.cidr
    }
    await vcnApi.addSecurityRule(params)
    toast.success('安全规则添加成功')
    showAddRuleModal.value = false
    await loadSecurityList()
  } catch (error: any) {
    toast.error(error.message || '添加失败')
  } finally {
    addingRule.value = false
  }
}

const releaseAllRules = async () => {
  if (!confirm('确定要放行所有规则吗？这将允许所有入站和出站流量。')) return
  const vcn = requireVcn()
  if (!vcn) return
  releasing.value = true
  try {
    await vcnApi.releaseSecurityRules({
      configId: props.userId,
      vcnId: vcn.id
    })
    toast.success('安全规则已放行')
    await loadSecurityList()
  } catch (error: any) {
    toast.error(error.message || '放行失败')
  } finally {
    releasing.value = false
  }
}

const deleteVcn = async () => {
  if (!confirm(`确定要删除VCN "${props.vcn?.displayName}" 吗？此操作将删除VCN及其所有子网、网关等资源，且不可恢复！`))
    return
  const vcn = requireVcn()
  if (!vcn) return
  deleting.value = true
  try {
    await vcnApi.delete({
      configId: props.userId,
      vcnId: vcn.id
    })
    toast.success('VCN删除成功')
    emit('refresh')
    close()
  } catch (error: any) {
    toast.error(error.message || '删除失败')
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <Modal
    :open="open"
    max-width="max-w-4xl"
    panel-class="max-h-[90vh] flex flex-col"
    @update:open="emit('update:open', $event)"
  >
    <template #title>
      <Shield class="w-5 h-5 text-primary" />
      安全列表 - {{ vcn?.displayName }}
    </template>

    <div class="flex-1 overflow-y-auto p-6">
      <div v-if="loading" class="flex items-center justify-center py-12">
        <Loader2 class="w-10 h-10 animate-spin text-primary" />
      </div>

      <div v-else-if="securityList" class="space-y-6">
        <!-- 操作按钮 -->
        <div class="flex gap-2">
          <Button variant="success" :disabled="releasing" @click="releaseAllRules">
            <Loader2 v-if="releasing" class="w-4 h-4 animate-spin" />
            <Unlock v-else class="w-4 h-4" />
            放行所有规则
          </Button>
          <Button variant="destructive" :disabled="deleting" @click="deleteVcn">
            <Loader2 v-if="deleting" class="w-4 h-4 animate-spin" />
            <Trash2 v-else class="w-4 h-4" />
            删除VCN
          </Button>
        </div>

        <!-- 入站规则 -->
        <Card class="p-4">
          <div class="flex justify-between items-center mb-4">
            <h3 class="text-lg font-semibold text-success flex items-center gap-2">入站规则 (Ingress)</h3>
            <Button size="sm" @click="openAddRuleForm('ingress')">
              <Plus class="w-4 h-4" />
              添加规则
            </Button>
          </div>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>协议</TableHead>
                <TableHead>来源</TableHead>
                <TableHead>端口</TableHead>
                <TableHead>描述</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-for="(rule, index) in securityList.ingressRules" :key="'in-' + index">
                <TableCell>
                  <Badge variant="info">{{ rule.protocolName }}</Badge>
                </TableCell>
                <TableCell class="font-mono text-xs">{{ rule.source }}</TableCell>
                <TableCell>{{ formatPortRange(rule) }}</TableCell>
                <TableCell class="text-muted-foreground">{{ rule.description || '-' }}</TableCell>
              </TableRow>
              <TableRow v-if="!securityList.ingressRules?.length">
                <TableCell colspan="4" class="text-center text-muted-foreground py-8">暂无入站规则</TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </Card>

        <!-- 出站规则 -->
        <Card class="p-4">
          <div class="flex justify-between items-center mb-4">
            <h3 class="text-lg font-semibold text-primary flex items-center gap-2">出站规则 (Egress)</h3>
            <Button size="sm" @click="openAddRuleForm('egress')">
              <Plus class="w-4 h-4" />
              添加规则
            </Button>
          </div>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>协议</TableHead>
                <TableHead>目标</TableHead>
                <TableHead>端口</TableHead>
                <TableHead>描述</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-for="(rule, index) in securityList.egressRules" :key="'out-' + index">
                <TableCell>
                  <Badge variant="info">{{ rule.protocolName }}</Badge>
                </TableCell>
                <TableCell class="font-mono text-xs">{{ rule.destination }}</TableCell>
                <TableCell>{{ formatPortRange(rule) }}</TableCell>
                <TableCell class="text-muted-foreground">{{ rule.description || '-' }}</TableCell>
              </TableRow>
              <TableRow v-if="!securityList.egressRules?.length">
                <TableCell colspan="4" class="text-center text-muted-foreground py-8">暂无出站规则</TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </Card>
      </div>
    </div>

    <div class="p-6 border-t border-border">
      <Button variant="outline" class="w-full" @click="close">关闭</Button>
    </div>
  </Modal>

  <!-- 添加规则弹窗 -->
  <Modal :open="showAddRuleModal" max-width="max-w-lg" z-class="z-[60]" @update:open="showAddRuleModal = $event">
    <template #title>添加{{ addRuleForm.isIngress ? '入站' : '出站' }}规则</template>

    <div class="p-6 space-y-4">
      <div>
        <label class="block text-sm font-medium mb-2">协议</label>
        <select
          v-model="addRuleForm.protocol"
          class="w-full h-10 px-3 rounded-md border border-input bg-background text-sm"
        >
          <option value="all">所有协议</option>
          <option value="6">TCP</option>
          <option value="17">UDP</option>
          <option value="1">ICMP</option>
        </select>
      </div>

      <div>
        <label class="block text-sm font-medium mb-2">
          {{ addRuleForm.isIngress ? '来源 CIDR' : '目标 CIDR' }}
        </label>
        <Input v-model="addRuleForm.cidr" placeholder="0.0.0.0/0 或 ::/0" />
      </div>

      <div v-if="['6', '17'].includes(addRuleForm.protocol)" class="space-y-2">
        <div class="grid grid-cols-2 gap-4">
          <div>
            <label class="block text-sm font-medium mb-2">端口范围(最小)</label>
            <Input v-model.number="addRuleForm.portMin" type="number" min="1" max="65535" placeholder="1" />
          </div>
          <div>
            <label class="block text-sm font-medium mb-2">端口范围(最大)</label>
            <Input v-model.number="addRuleForm.portMax" type="number" min="1" max="65535" placeholder="65535" />
          </div>
        </div>
        <p v-if="allPortsSelected" class="text-xs text-muted-foreground">
          端口 1-65535 将按「所有协议」放行，同时覆盖 UDP 与 ICMP
        </p>
      </div>

      <div>
        <label class="block text-sm font-medium mb-2">描述(可选)</label>
        <Input v-model="addRuleForm.description" placeholder="规则描述" />
      </div>
    </div>

    <div class="p-6 border-t border-border flex gap-3">
      <Button variant="outline" class="flex-1" @click="showAddRuleModal = false">取消</Button>
      <Button class="flex-1" :disabled="addingRule" @click="submitAddRule">
        <Loader2 v-if="addingRule" class="w-4 h-4 animate-spin" />
        {{ addingRule ? '添加中...' : '添加规则' }}
      </Button>
    </div>
  </Modal>
</template>
