import NextLink from 'next/link'

import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'

export default function NotFound() {
  return (
    <EmptyState title="Not found" description="It may have been deleted.">
      <Button asChild variant="outline">
        <NextLink href="/teams">Go to teams</NextLink>
      </Button>
    </EmptyState>
  )
}
