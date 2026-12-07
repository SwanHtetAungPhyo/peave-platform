import type { Metadata } from 'next'
import NextLink from 'next/link'
import { notFound } from 'next/navigation'

import { Badge, Code, DataList, Flex, Heading, Link, Stack, Table, Text } from '@chakra-ui/react'

import { KeyTable } from '@/components/admin/key-table'
import { CreateKeyDialog } from '@/components/admin/keys'
import { DataTable, ErrorMessage, Pager } from '@/components/admin/parts'
import { DeleteTeamDialog, MemberDialog, RemoveMemberDialog, TeamDialog } from '@/components/admin/teams'
import { Page } from '@/components/ui/page'
import { formatDate } from '@/lib/format'
import { allUsers, gateway } from '@/lib/gateway'

export const metadata: Metadata = { title: 'Team' }

interface Props {
  params: Promise<{ id: string }>
  searchParams: Promise<{ cursor?: string }>
}

export default async function TeamPage({ params, searchParams }: Props) {
  const { id } = await params
  const { cursor } = await searchParams
  const path = { team_id: id }
  const [team, members, keys, users] = await Promise.all([
    gateway((api) => api.GET('/admin/teams/{team_id}', { params: { path } })),
    gateway((api) => api.GET('/admin/teams/{team_id}/members', { params: { path, query: { limit: 100, cursor } } })),
    gateway((api) => api.GET('/admin/keys', { params: { query: { team_id: id, limit: 100 } } })),
    allUsers(),
  ])
  if (team.status === 404 || team.status === 400) notFound()

  if (team.error !== undefined) {
    return (
      <Page.Root>
        <Page.Header title="Team" />
        <Page.Body>
          <ErrorMessage>{team.error}</ErrorMessage>
        </Page.Body>
      </Page.Root>
    )
  }

  const { settings } = team.data
  const names = new Map(users.data?.map((u) => [u.id, u.name]))
  const memberIds = new Set(members.data?.data.map((m) => m.user_id))

  return (
    <Page.Root>
      <Page.Header
        title={settings.name}
        actions={
          <Flex gap="2">
            <TeamDialog team={team.data} />
            <DeleteTeamDialog team={team.data} />
          </Flex>
        }
      />
      <Page.Body>
        <Stack gap="10">
          <DataList.Root orientation="horizontal">
            <DataList.Item>
              <DataList.ItemLabel minW="40">ID</DataList.ItemLabel>
              <DataList.ItemValue>
                <Code size="xs" colorPalette="gray">{team.data.id}</Code>
              </DataList.ItemValue>
            </DataList.Item>
            <DataList.Item>
              <DataList.ItemLabel minW="40">Requests per minute</DataList.ItemLabel>
              <DataList.ItemValue>{settings.requests_per_minute}</DataList.ItemValue>
            </DataList.Item>
            <DataList.Item>
              <DataList.ItemLabel minW="40">Allowed models</DataList.ItemLabel>
              <DataList.ItemValue flexWrap="wrap" gap="1">
                {settings.allowed_models ? settings.allowed_models.map((m) => <Badge key={m}>{m}</Badge>) : 'All'}
                {settings.allowed_models?.length === 0 && 'None'}
              </DataList.ItemValue>
            </DataList.Item>
            <DataList.Item>
              <DataList.ItemLabel minW="40">Created</DataList.ItemLabel>
              <DataList.ItemValue>{formatDate(team.data.created_at)}</DataList.ItemValue>
            </DataList.Item>
          </DataList.Root>

          <Section
            title="API keys"
            action={<CreateKeyDialog teams={[team.data]} variant="outline" />}
            error={keys.error}
            empty={keys.data?.data.length === 0 && 'This team has no keys yet.'}
          >
            <KeyTable keys={keys.data?.data ?? []} />
            {keys.data?.next_cursor && (
              <Link asChild mt="3">
                <NextLink href={`/keys?team=${id}`}>See all of this team’s keys</NextLink>
              </Link>
            )}
          </Section>

          <Section
            title="Members"
            action={<MemberDialog teamId={id} users={users.data?.filter((u) => !memberIds.has(u.id))} />}
            error={members.error ?? users.error}
            empty={members.data?.data.length === 0 && 'This team has no members yet.'}
          >
            <DataTable actions columns={['Name', 'Position', 'Status', 'Added']}>
              {members.data?.data.map((m) => {
                const name = names.get(m.user_id) ?? m.user_id
                return (
                  <Table.Row key={m.relation_id}>
                    <Table.Cell fontWeight="medium">{name}</Table.Cell>
                    <Table.Cell>{m.position}</Table.Cell>
                    <Table.Cell>
                      <Badge colorPalette={m.is_active_member ? 'green' : 'gray'}>{m.is_active_member ? 'Active' : 'Inactive'}</Badge>
                    </Table.Cell>
                    <Table.Cell>{formatDate(m.created_at)}</Table.Cell>
                    <Table.Cell>
                      <Flex justify="flex-end">
                        <MemberDialog teamId={id} member={m} name={name} />
                        <RemoveMemberDialog teamId={id} userId={m.user_id} name={name} />
                      </Flex>
                    </Table.Cell>
                  </Table.Row>
                )
              })}
            </DataTable>
            <Pager path={`/teams/${id}`} cursor={cursor} next={members.data?.next_cursor} />
          </Section>
        </Stack>
      </Page.Body>
    </Page.Root>
  )
}

interface SectionProps {
  title: string
  action: React.ReactNode
  error?: string
  empty?: React.ReactNode
  children: React.ReactNode
}

function Section({ title, action, error, empty, children }: SectionProps) {
  return (
    <section>
      <Flex justify="space-between" align="center" mb="3">
        <Heading as="h3" size="md">
          {title}
        </Heading>
        {action}
      </Flex>
      {error !== undefined ? <ErrorMessage>{error}</ErrorMessage> : empty ? <Text color="fg.muted">{empty}</Text> : children}
    </section>
  )
}
