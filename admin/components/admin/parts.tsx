'use client'

import NextLink from 'next/link'

import { Alert, Badge, Box, Flex, Table } from '@chakra-ui/react'

import { Button } from '@/components/ui/button'
import { type KeyStatus } from '@/lib/format'

export function ErrorMessage({ children }: { children: React.ReactNode }) {
  return (
    <Alert.Root status="error">
      <Alert.Indicator />
      <Alert.Title>{children}</Alert.Title>
    </Alert.Root>
  )
}

const statusColor: Record<KeyStatus, string> = { active: 'green', expired: 'orange', revoked: 'red' }

export function StatusBadge({ status }: { status: KeyStatus }) {
  return (
    <Badge colorPalette={statusColor[status]} textTransform="capitalize">
      {status}
    </Badge>
  )
}

/** With actions, the last column is for the row's buttons, and only screen readers get its heading. */
export function DataTable({ columns, actions, children }: { columns: string[]; actions?: boolean; children: React.ReactNode }) {
  return (
    <Box overflowX="auto" borderWidth="1px" rounded="l3">
      <Table.Root size="sm" css={{ '& td, & th': { whiteSpace: 'nowrap', paddingInline: '3' }, '& tr:last-of-type td': { borderBottomWidth: 0 } }}>
        <Table.Header>
          <Table.Row>
            {columns.map((c) => (
              <Table.ColumnHeader key={c}>{c}</Table.ColumnHeader>
            ))}
            {actions && (
              <Table.ColumnHeader>
                <Box srOnly>Actions</Box>
              </Table.ColumnHeader>
            )}
          </Table.Row>
        </Table.Header>
        <Table.Body>{children}</Table.Body>
      </Table.Root>
    </Box>
  )
}

/** The gateway only gives a cursor for the next page, so the way back is to the first one. */
export function Pager({ path, query = {}, cursor, next }: { path: string; query?: Record<string, string>; cursor?: string; next?: string }) {
  if (!cursor && !next) return null
  const href = (c?: string) => {
    const params = new URLSearchParams({ ...query, ...(c ? { cursor: c } : {}) }).toString()
    return params ? `${path}?${params}` : path
  }
  return (
    <Flex as="nav" aria-label="Pages" gap="2" justify="flex-end" mt="4">
      {cursor && (
        <Button asChild size="sm" variant="outline">
          <NextLink href={href()}>First page</NextLink>
        </Button>
      )}
      {next && (
        <Button asChild size="sm" variant="outline">
          <NextLink href={href(next)} prefetch={false}>
            Next page
          </NextLink>
        </Button>
      )}
    </Flex>
  )
}
