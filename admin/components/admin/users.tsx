'use client'

import { Field, Input, Switch, Text } from '@chakra-ui/react'

import { createUser, deleteUser, updateUser } from '@/app/actions'
import type { User } from '@/lib/gateway'

import { FormDialog } from './form-dialog'

export function UserDialog({ user }: { user?: User }) {
  return (
    <FormDialog
      trigger={user ? 'Edit' : 'New user'}
      triggerProps={user ? { variant: 'ghost', size: 'xs', 'aria-label': `Edit ${user.name}` } : { variant: 'solid' }}
      title={user ? `Edit ${user.name}` : 'New user'}
      submitLabel={user ? 'Save' : 'Create user'}
      success={user ? 'User saved' : 'User created'}
      onSubmit={(form) => {
        const settings = {
          name: String(form.get('name')),
          is_admin: form.get('is_admin') !== null,
          password: String(form.get('password')) || undefined,
        }
        return user ? updateUser(user.id, settings) : createUser({ ...settings, id: String(form.get('id')) || undefined })
      }}
    >
      <Field.Root required>
        <Field.Label>Name</Field.Label>
        <Input name="name" autoComplete="off" maxLength={100} defaultValue={user?.name} />
      </Field.Root>
      {!user && (
        <Field.Root>
          <Field.Label>ID</Field.Label>
          <Input
            name="id"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            maxLength={64}
            pattern="[a-z0-9][a-z0-9._@\-]*"
            title="Lowercase letters, digits and . _ @ -"
            placeholder="ann"
          />
          <Field.HelperText>For signing in. You cannot change it later. Leave empty to get a generated one.</Field.HelperText>
        </Field.Root>
      )}
      <Field.Root>
        <Switch.Root name="is_admin" defaultChecked={user?.is_admin}>
          <Switch.HiddenInput />
          <Switch.Control />
          <Switch.Label>Admin</Switch.Label>
        </Switch.Root>
        <Field.HelperText>Admins can sign in here and manage everything. They need a password.</Field.HelperText>
      </Field.Root>
      <Field.Root>
        <Field.Label>{user ? 'New password' : 'Password'}</Field.Label>
        <Input name="password" type="password" autoComplete="new-password" minLength={12} maxLength={72} />
        <Field.HelperText>
          At least 12 characters. {user ? 'Leave empty to keep the current one. A new one signs this user out.' : 'Only admins need one.'}
        </Field.HelperText>
      </Field.Root>
    </FormDialog>
  )
}

export function DeleteUserDialog({ user }: { user: User }) {
  return (
    <FormDialog
      danger
      trigger="Delete"
      triggerProps={{ variant: 'ghost', size: 'xs', colorPalette: 'red', 'aria-label': `Delete ${user.name}` }}
      title={`Delete ${user.name}?`}
      submitLabel="Delete user"
      success="User deleted"
      onSubmit={() => deleteUser(user.id)}
    >
      <Text>This also removes the user from every team. Keys belong to teams, so they keep working.</Text>
    </FormDialog>
  )
}
