'use client'

import { useActionState } from 'react'

import { Alert, Card, Field, Flex, Input, Stack } from '@chakra-ui/react'

import { login } from '@/app/actions'
import { Button } from '@/components/ui/button'

export function LoginForm({ expired }: { expired: boolean }) {
  // A server action as the form's action is sent with POST even before the
  // page's JavaScript has loaded, so the password never ends up in the URL.
  const [{ id, error }, action, pending] = useActionState(login, {
    error: expired ? 'Your session has ended. Sign in again.' : undefined,
  })

  return (
    <Flex as="main" minH="100dvh" align="center" justify="center" p="4" bg="bg.subtle">
      <Card.Root width="full" maxW="sm">
        <Card.Header>
          <Card.Title as="h1">Gateway admin</Card.Title>
          <Card.Description>Sign in with your admin ID and password.</Card.Description>
        </Card.Header>
        <Card.Body>
          <form action={action}>
            <Stack gap="4">
              {error && (
                <Alert.Root status="error" size="sm">
                  <Alert.Indicator />
                  <Alert.Title>{error}</Alert.Title>
                </Alert.Root>
              )}
              <Field.Root required>
                <Field.Label>ID</Field.Label>
                <Input name="id" autoComplete="username" autoCapitalize="none" spellCheck={false} maxLength={100} defaultValue={id} autoFocus />
              </Field.Root>
              <Field.Root required>
                <Field.Label>Password</Field.Label>
                <Input name="password" type="password" autoComplete="current-password" />
              </Field.Root>
              <Button type="submit" variant="solid" loading={pending}>
                Sign in
              </Button>
            </Stack>
          </form>
        </Card.Body>
      </Card.Root>
    </Flex>
  )
}
