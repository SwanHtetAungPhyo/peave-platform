import NextLink from 'next/link'

import { Code, Flex, Link, Table } from '@chakra-ui/react'

import { formatDate, formatDateTime, keyStatus } from '@/lib/format'
import type { Key } from '@/lib/gateway'

import { EditKeyDialog, RevokeKeyDialog } from './keys'
import { DataTable, StatusBadge } from './parts'

export function KeyTable({ keys, showTeam }: { keys: Key[]; showTeam?: boolean }) {
  return (
    <DataTable actions columns={['Name', 'ID', ...(showTeam ? ['Team'] : []), 'Status', 'Last used', 'Expires']}>
      {keys.map((k) => {
        const status = keyStatus(k)
        return (
          <Table.Row key={k.id}>
            <Table.Cell fontWeight="medium">{k.name}</Table.Cell>
            <Table.Cell>
              <Code size="xs" colorPalette="gray">{k.id}</Code>
            </Table.Cell>
            {showTeam && (
              <Table.Cell>
                <Link asChild>
                  <NextLink href={`/teams/${k.team_id}`} prefetch={false}>
                    {k.team_id}
                  </NextLink>
                </Link>
              </Table.Cell>
            )}
            <Table.Cell>
              <StatusBadge status={status} />
            </Table.Cell>
            <Table.Cell>{k.last_used_at ? formatDateTime(k.last_used_at) : 'Never'}</Table.Cell>
            <Table.Cell>{k.expires_at ? formatDate(k.expires_at) : 'Never'}</Table.Cell>
            <Table.Cell>
              {status !== 'revoked' && (
                <Flex justify="flex-end">
                  <EditKeyDialog apiKey={k} />
                  <RevokeKeyDialog apiKey={k} />
                </Flex>
              )}
            </Table.Cell>
          </Table.Row>
        )
      })}
    </DataTable>
  )
}
