import type { Metadata } from 'next'

import { Flex } from '@chakra-ui/react'
import { LuKeyRound } from 'react-icons/lu'

import { KeyTable } from '@/components/admin/key-table'
import { CreateKeyDialog, TeamFilter } from '@/components/admin/keys'
import { ErrorMessage, Pager } from '@/components/admin/parts'
import { EmptyState } from '@/components/ui/empty-state'
import { Page } from '@/components/ui/page'
import { allTeams, gateway } from '@/lib/gateway'

export const metadata: Metadata = { title: 'API keys' }

export default async function KeysPage({ searchParams }: { searchParams: Promise<{ cursor?: string; team?: string }> }) {
  const { cursor, team } = await searchParams
  const [keys, teams] = await Promise.all([
    gateway((api) => api.GET('/admin/keys', { params: { query: { cursor, team_id: team || undefined } } })),
    allTeams(),
  ])
  const error = keys.error ?? teams.error

  return (
    <Page.Root>
      <Page.Header
        title="API keys"
        description="A key belongs to a team and uses its limits."
        actions={
          <Flex gap="2">
            <TeamFilter teams={teams.data ?? []} value={team} />
            <CreateKeyDialog teams={teams.data ?? []} />
          </Flex>
        }
      />
      <Page.Body>
        {error !== undefined && <ErrorMessage>{error}</ErrorMessage>}
        {keys.data?.data.length === 0 && (
          <EmptyState icon={<LuKeyRound />} title="No keys here" description="Create a key so that an app can call the gateway." />
        )}
        {!!keys.data?.data.length && <KeyTable keys={keys.data.data} showTeam />}
        <Pager path="/keys" query={team ? { team } : {}} cursor={cursor} next={keys.data?.next_cursor} />
      </Page.Body>
    </Page.Root>
  )
}
