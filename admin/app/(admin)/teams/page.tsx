import type { Metadata } from 'next'
import NextLink from 'next/link'

import { Code, Link, Table } from '@chakra-ui/react'
import { LuUsers } from 'react-icons/lu'

import { DataTable, ErrorMessage, Pager } from '@/components/admin/parts'
import { TeamDialog } from '@/components/admin/teams'
import { EmptyState } from '@/components/ui/empty-state'
import { Page } from '@/components/ui/page'
import { formatDate } from '@/lib/format'
import { gateway } from '@/lib/gateway'

export const metadata: Metadata = { title: 'Teams' }

export default async function TeamsPage({ searchParams }: { searchParams: Promise<{ cursor?: string }> }) {
  const { cursor } = await searchParams
  const teams = await gateway((api) => api.GET('/admin/teams', { params: { query: { cursor } } }))

  return (
    <Page.Root>
      <Page.Header title="Teams" description="Each team has its own keys and request limit." actions={<TeamDialog />} />
      <Page.Body>
        {teams.error !== undefined ? (
          <ErrorMessage>{teams.error}</ErrorMessage>
        ) : teams.data.data.length === 0 ? (
          <EmptyState icon={<LuUsers />} title="No teams yet" description="Create a team, then give it an API key." />
        ) : (
          <DataTable columns={['Name', 'ID', 'Requests per minute', 'Models', 'Created']}>
            {teams.data.data.map((t) => (
              <Table.Row key={t.id}>
                <Table.Cell fontWeight="medium">
                  <Link asChild>
                    <NextLink href={`/teams/${t.id}`} prefetch={false}>
                      {t.settings.name}
                    </NextLink>
                  </Link>
                </Table.Cell>
                <Table.Cell>
                  <Code size="xs" colorPalette="gray">{t.id}</Code>
                </Table.Cell>
                <Table.Cell>{t.settings.requests_per_minute}</Table.Cell>
                <Table.Cell>{t.settings.allowed_models ? `${t.settings.allowed_models.length} listed` : 'All'}</Table.Cell>
                <Table.Cell>{formatDate(t.created_at)}</Table.Cell>
              </Table.Row>
            ))}
          </DataTable>
        )}
        <Pager path="/teams" cursor={cursor} next={teams.data?.next_cursor} />
      </Page.Body>
    </Page.Root>
  )
}
