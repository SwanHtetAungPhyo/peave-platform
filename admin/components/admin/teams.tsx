'use client'

import { useState } from 'react'

import { Field, Input, NativeSelect, Switch, Text, Textarea } from '@chakra-ui/react'

import { createTeam, deleteTeam, removeMember, saveMember, updateTeam } from '@/app/actions'
import type { Member, Team, User } from '@/lib/gateway'
import { parseModels } from '@/lib/format'

import { FormDialog } from './form-dialog'

export function TeamDialog({ team }: { team?: Team }) {
  return (
    <FormDialog
      trigger={team ? 'Edit' : 'New team'}
      triggerProps={{ variant: team ? 'outline' : 'solid' }}
      title={team ? `Edit ${team.settings.name}` : 'New team'}
      submitLabel={team ? 'Save' : 'Create team'}
      success={team ? 'Team saved' : 'Team created'}
      onSubmit={async (form) => {
        const models = parseModels(String(form.get('models') ?? ''))
        const all = form.get('all_models') !== null
        if (!all && models.length === 0) return { error: 'List at least one model, or allow every model.' }
        const settings = {
          name: String(form.get('name')),
          requests_per_minute: Number(form.get('requests_per_minute')),
          ...(all ? {} : { allowed_models: models }),
        }
        return team ? updateTeam(team.id, settings) : createTeam(String(form.get('id')), settings)
      }}
    >
      <TeamFields team={team} />
    </FormDialog>
  )
}

function TeamFields({ team }: { team?: Team }) {
  const [all, setAll] = useState(!team?.settings.allowed_models)
  return (
    <>
      <Field.Root required>
        <Field.Label>Name</Field.Label>
        <Input name="name" maxLength={100} defaultValue={team?.settings.name} placeholder="Acme" />
      </Field.Root>
      {!team && (
        <Field.Root required>
          <Field.Label>ID</Field.Label>
          <Input name="id" maxLength={63} pattern="[a-z0-9][a-z0-9\-]*" title="Lowercase letters, digits and hyphens" placeholder="acme" />
          <Field.HelperText>Lowercase letters, digits and hyphens. You cannot change it later.</Field.HelperText>
        </Field.Root>
      )}
      <Field.Root required>
        <Field.Label>Requests per minute</Field.Label>
        <Input name="requests_per_minute" type="number" min={1} max={1_000_000} step={1} defaultValue={team?.settings.requests_per_minute ?? 60} />
        <Field.HelperText>Shared by all of the team’s keys.</Field.HelperText>
      </Field.Root>
      <Switch.Root name="all_models" checked={all} onCheckedChange={(e) => setAll(e.checked)}>
        <Switch.HiddenInput />
        <Switch.Control />
        <Switch.Label>Allow every model</Switch.Label>
      </Switch.Root>
      {!all && (
        <Field.Root>
          <Field.Label>Allowed models</Field.Label>
          <Textarea name="models" rows={4} defaultValue={team?.settings.allowed_models?.join('\n')} placeholder={'auto\ngemini-3.5-flash-lite'} />
          <Field.HelperText>One per line. The gateway saves this list but does not enforce it yet.</Field.HelperText>
        </Field.Root>
      )}
    </>
  )
}

export function DeleteTeamDialog({ team }: { team: Team }) {
  return (
    <FormDialog
      danger
      trigger="Delete"
      triggerProps={{ variant: 'outline', colorPalette: 'red' }}
      title={`Delete ${team.settings.name}?`}
      submitLabel="Delete team"
      success="Team deleted"
      onSubmit={() => deleteTeam(team.id)}
    >
      <Text>This also deletes its memberships and its revoked keys. Revoke the team’s other keys first.</Text>
    </FormDialog>
  )
}

/** Adds one of the users, or edits the given member. */
export function MemberDialog({ teamId, member, name, users = [] }: { teamId: string; member?: Member; name?: string; users?: User[] }) {
  return (
    <FormDialog
      trigger={member ? 'Edit' : 'Add member'}
      triggerProps={member ? { variant: 'ghost', size: 'xs', 'aria-label': `Edit ${name}` } : { variant: 'outline' }}
      title={member ? `Edit ${name}` : 'Add member'}
      submitLabel={member ? 'Save' : 'Add member'}
      success={member ? 'Member saved' : 'Member added'}
      onSubmit={(form) =>
        saveMember(teamId, member?.user_id ?? String(form.get('user_id')), {
          position: String(form.get('position')),
          is_active_member: form.get('is_active_member') !== null,
        })
      }
    >
      {!member && (
        <Field.Root required>
          <Field.Label>User</Field.Label>
          <NativeSelect.Root>
            <NativeSelect.Field name="user_id" defaultValue="">
              <option value="" disabled>
                {users.length ? 'Choose a user' : 'Every user is already a member'}
              </option>
              {users.map((u) => (
                <option key={u.id} value={u.id}>
                  {u.name} ({u.id.slice(0, 10)}…)
                </option>
              ))}
            </NativeSelect.Field>
            <NativeSelect.Indicator />
          </NativeSelect.Root>
        </Field.Root>
      )}
      <Field.Root required>
        <Field.Label>Position</Field.Label>
        <Input name="position" maxLength={100} defaultValue={member?.position} placeholder="Engineer" />
      </Field.Root>
      <Switch.Root name="is_active_member" defaultChecked={member?.is_active_member ?? true}>
        <Switch.HiddenInput />
        <Switch.Control />
        <Switch.Label>Active member</Switch.Label>
      </Switch.Root>
    </FormDialog>
  )
}

export function RemoveMemberDialog({ teamId, userId, name }: { teamId: string; userId: string; name: string }) {
  return (
    <FormDialog
      danger
      trigger="Remove"
      triggerProps={{ variant: 'ghost', size: 'xs', colorPalette: 'red', 'aria-label': `Remove ${name}` }}
      title={`Remove ${name}?`}
      submitLabel="Remove member"
      success="Member removed"
      onSubmit={() => removeMember(teamId, userId)}
    >
      <Text>The user stays in the gateway. You can add them to the team again.</Text>
    </FormDialog>
  )
}
