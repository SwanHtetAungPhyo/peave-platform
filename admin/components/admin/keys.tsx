'use client'

import { useState } from 'react'
import { useRouter } from 'next/navigation'

import { Alert, Clipboard, Field, Input, InputGroup, NativeSelect, Stack, Text } from '@chakra-ui/react'

import { createKey, revokeKey, updateKey } from '@/app/actions'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { IconButton } from '@/components/ui/icon-button'
import { fromLocalInput, toLocalInput } from '@/lib/format'
import type { Key, Team } from '@/lib/gateway'

import { FormDialog } from './form-dialog'

function ExpiryField({ expiresAt }: { expiresAt?: string }) {
  return (
    <Field.Root>
      <Field.Label>Expires</Field.Label>
      <Input name="expires_at" type="datetime-local" defaultValue={toLocalInput(expiresAt)} />
      <Field.HelperText>In your time zone. Leave empty for a key that does not expire.</Field.HelperText>
    </Field.Root>
  )
}

/** Creates a key for one of the teams. With one team, there is nothing to choose. */
export function CreateKeyDialog({ teams, variant = 'solid' }: { teams: Pick<Team, 'id' | 'settings'>[]; variant?: 'solid' | 'outline' }) {
  const [secret, setSecret] = useState('')
  return (
    <>
      <FormDialog
        trigger="New key"
        triggerProps={{ variant }}
        title="New API key"
        submitLabel="Create key"
        onSubmit={async (form) => {
          const res = await createKey({
            team_id: String(form.get('team_id')),
            name: String(form.get('name')),
            expires_at: fromLocalInput(String(form.get('expires_at'))),
          })
          if (res.secret) setSecret(res.secret)
          return res
        }}
      >
        <Field.Root required>
          <Field.Label>Name</Field.Label>
          <Input name="name" maxLength={100} placeholder="billing-service" />
          <Field.HelperText>What will use this key?</Field.HelperText>
        </Field.Root>
        <Field.Root required>
          <Field.Label>Team</Field.Label>
          <NativeSelect.Root>
            <NativeSelect.Field name="team_id" defaultValue={teams.length === 1 ? teams[0].id : ''}>
              <option value="" disabled>
                Choose a team
              </option>
              {teams.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.settings.name} ({t.id})
                </option>
              ))}
            </NativeSelect.Field>
            <NativeSelect.Indicator />
          </NativeSelect.Root>
        </Field.Root>
        <ExpiryField />
      </FormDialog>
      <SecretDialog secret={secret} onClose={() => setSecret('')} />
    </>
  )
}

function SecretDialog({ secret, onClose }: { secret: string; onClose: () => void }) {
  return (
    // Only the button closes it, because the key cannot be shown again.
    <Dialog.Root open={secret !== ''} closeOnInteractOutside={false} closeOnEscape={false} onOpenChange={(e) => !e.open && onClose()}>
      <Dialog.Content>
        <Dialog.Header>
          <Dialog.Title>Copy your new key</Dialog.Title>
        </Dialog.Header>
        <Dialog.Body>
          <Stack gap="4">
            <Alert.Root status="warning" size="sm">
              <Alert.Indicator />
              <Alert.Title>This is the only time you can see it.</Alert.Title>
            </Alert.Root>
            <Clipboard.Root value={secret}>
              <InputGroup
                endElement={
                  <Clipboard.Trigger asChild>
                    <IconButton aria-label="Copy key" variant="ghost" size="xs" me="-2">
                      <Clipboard.Indicator />
                    </IconButton>
                  </Clipboard.Trigger>
                }
              >
                <Clipboard.Input asChild>
                  <Input readOnly aria-label="New key" fontFamily="mono" fontSize="xs" />
                </Clipboard.Input>
              </InputGroup>
            </Clipboard.Root>
          </Stack>
        </Dialog.Body>
        <Dialog.Footer>
          <Button variant="solid" onClick={onClose}>
            I have saved it
          </Button>
        </Dialog.Footer>
      </Dialog.Content>
    </Dialog.Root>
  )
}

export function EditKeyDialog({ apiKey }: { apiKey: Key }) {
  return (
    <FormDialog
      trigger="Edit"
      triggerProps={{ variant: 'ghost', size: 'xs', 'aria-label': `Edit ${apiKey.name}` }}
      title={`Edit ${apiKey.name}`}
      submitLabel="Save"
      success="Key saved"
      onSubmit={(form) => {
        const value = String(form.get('expires_at'))
        return updateKey(apiKey.id, {
          name: String(form.get('name')),
          // The input has no seconds, so keep the exact time unless it was changed.
          expires_at: value === toLocalInput(apiKey.expires_at) ? apiKey.expires_at : fromLocalInput(value),
        })
      }}
    >
      <Field.Root required>
        <Field.Label>Name</Field.Label>
        <Input name="name" maxLength={100} defaultValue={apiKey.name} />
      </Field.Root>
      <ExpiryField expiresAt={apiKey.expires_at} />
    </FormDialog>
  )
}

export function RevokeKeyDialog({ apiKey }: { apiKey: Key }) {
  return (
    <FormDialog
      danger
      trigger="Revoke"
      triggerProps={{ variant: 'ghost', size: 'xs', colorPalette: 'red', 'aria-label': `Revoke ${apiKey.name}` }}
      title={`Revoke ${apiKey.name}?`}
      submitLabel="Revoke key"
      success="Key revoked"
      onSubmit={() => revokeKey(apiKey.id)}
    >
      <Text>Apps that use this key stop working within 10 seconds. You cannot undo this.</Text>
    </FormDialog>
  )
}

export function TeamFilter({ teams, value = '' }: { teams: Team[]; value?: string }) {
  const router = useRouter()
  return (
    <NativeSelect.Root size="sm" width="auto" maxW="56">
      <NativeSelect.Field
        aria-label="Filter by team"
        value={value}
        onChange={(e) => router.push(e.target.value ? `/keys?team=${encodeURIComponent(e.target.value)}` : '/keys')}
      >
        <option value="">All teams</option>
        {teams.map((t) => (
          <option key={t.id} value={t.id}>
            {t.settings.name}
          </option>
        ))}
      </NativeSelect.Field>
      <NativeSelect.Indicator />
    </NativeSelect.Root>
  )
}
