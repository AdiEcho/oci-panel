import { Edit, KeyRound, LockKeyhole, Mail, MoreHorizontal, ShieldOff, Trash2, Users } from 'lucide-react'
import { Badge, statusTone } from '@/components/ui/status-badge'
import { Button } from '@/components/ui/button'
import { Panel } from '@/components/ui/panel'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger
} from '@/components/ui/dropdown-menu'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import type { TenantUser } from './types'

interface UserListCardProps {
  users: TenantUser[]
  onEdit: (user: TenantUser) => void
  onResetPassword: (user: TenantUser) => void
  onClearMfa: (user: TenantUser) => void
  onClearApiKeys: (user: TenantUser) => void
  onDelete: (user: TenantUser) => void
}

const headClass = 'text-[11.5px] font-medium text-muted-foreground'

/** 租户「用户管理卡片」：用户列表与编辑/重置密码/清除 MFA/清除 API/删除动作。 */
export function UserListCard({ users, onEdit, onResetPassword, onClearMfa, onClearApiKeys, onDelete }: UserListCardProps) {
  return (
    <Panel flush title={`用户列表 (${users.length})`} icon={<Users />}>
      {users.length === 0 ? (
        <Empty className="border-0 py-12">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <Users />
            </EmptyMedia>
            <EmptyTitle>暂无用户</EmptyTitle>
            <EmptyDescription>该租户下没有可显示的用户。</EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className={headClass}>用户</TableHead>
              <TableHead className={headClass}>状态</TableHead>
              <TableHead className={headClass}>创建时间</TableHead>
              <TableHead className={headClass}>最近登录</TableHead>
              <TableHead className={`${headClass} text-right`}>操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {users.map(user => (
              <TableRow key={user.id}>
                <TableCell>
                  <div className="text-[12.5px] font-medium text-foreground">{user.name}</div>
                  {user.email ? (
                    <div className="mt-0.5 flex items-center gap-1 text-[11px] text-muted-foreground">
                      <Mail className="size-3" />
                      <span className="truncate">{user.email}</span>
                    </div>
                  ) : null}
                </TableCell>
                <TableCell>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Badge dot tone={statusTone(user.state)}>
                      {user.state ?? '-'}
                    </Badge>
                    {user.isMfaActivated ? <Badge tone="success">MFA</Badge> : null}
                    {user.emailVerified ? <Badge tone="info">已验证</Badge> : null}
                  </div>
                </TableCell>
                <TableCell className="font-mono text-[11px] text-muted-foreground">{user.createTime || '-'}</TableCell>
                <TableCell className="font-mono text-[11px] text-muted-foreground">
                  {user.lastSuccessfulLoginTime || '-'}
                </TableCell>
                <TableCell className="text-right">
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button variant="ghost" size="icon-sm" aria-label="用户操作" title="用户操作">
                        <MoreHorizontal />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end" className="w-44">
                      <DropdownMenuItem onSelect={() => onEdit(user)}>
                        <Edit />
                        编辑
                      </DropdownMenuItem>
                      <DropdownMenuItem onSelect={() => onResetPassword(user)}>
                        <KeyRound />
                        重置密码
                      </DropdownMenuItem>
                      {user.isMfaActivated ? (
                        <DropdownMenuItem onSelect={() => onClearMfa(user)}>
                          <LockKeyhole />
                          清除 MFA
                        </DropdownMenuItem>
                      ) : null}
                      <DropdownMenuItem onSelect={() => onClearApiKeys(user)}>
                        <ShieldOff />
                        清除 API 密钥
                      </DropdownMenuItem>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem variant="destructive" onSelect={() => onDelete(user)}>
                        <Trash2 />
                        删除
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </Panel>
  )
}
