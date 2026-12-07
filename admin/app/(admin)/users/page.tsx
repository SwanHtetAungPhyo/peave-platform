import type { Metadata } from 'next'

import { Badge, Code, Flex, Table } from '@chakra-ui/react'
import { LuUser } from 'react-icons/lu'

import { DataTable, ErrorMessage, Pager } from '@/components/admin/parts'
import { DeleteUserDialog, UserDialog } from '@/components/admin/users'
import { EmptyState } from '@/components/ui/empty-state'
import { Page } from '@/components/ui/page'
import { formatDate } from '@/lib/format'
import { gateway } from '@/lib/gateway'

export const metadata: Metadata = { title: 'Users' }

export default async function UsersPage({ searchParams }: { searchParams: Promise<{ cursor?: string }> }) {
  const { cursor } = await searchParams
  const users = await gateway((api) => api.GET('/admin/users', { params: { query: { cursor } } }))

  return (
    <Page.Root>
      <Page.Header title="Users" description="People you can add to teams. Admins can also sign in here." actions={<UserDialog />} />
      <Page.Body>
        {users.error !== undefined ? (
          <ErrorMessage>{users.error}</ErrorMessage>
        ) : users.data.data.length === 0 ? (
          <EmptyState icon={<LuUser />} title="No users yet" description="Create a user, then add them to a team." />
        ) : (
          <DataTable actions columns={['Name', 'ID', 'Role', 'Created']}>
            {users.data.data.map((u) => (
              <Table.Row key={u.id}>
                <Table.Cell fontWeight="medium">{u.name}</Table.Cell>
                <Table.Cell>
                  <Code size="xs" colorPalette="gray">{u.id}</Code>
                </Table.Cell>
                <Table.Cell>{u.is_admin ? <Badge>Admin</Badge> : 'User'}</Table.Cell>
                <Table.Cell>{formatDate(u.created_at)}</Table.Cell>
                <Table.Cell>
                  <Flex justify="flex-end">
                    <UserDialog user={u} />
                    <DeleteUserDialog user={u} />
                  </Flex>
                </Table.Cell>
              </Table.Row>
            ))}
          </DataTable>
        )}
        <Pager path="/users" cursor={cursor} next={users.data?.next_cursor} />
      </Page.Body>
    </Page.Root>
  )
}
