'use client'

import { useState, useTransition } from 'react'

import { Alert, Stack } from '@chakra-ui/react'

import type { ActionResult } from '@/app/actions'
import { Button, type ButtonProps } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { toast } from '@/components/ui/toaster'

interface FormDialogProps {
  trigger: React.ReactNode
  triggerProps?: ButtonProps
  title: string
  submitLabel: string
  /** For actions that cannot be undone. */
  danger?: boolean
  /** Shown as a toast. Leave it out when onSubmit shows its own result. */
  success?: string
  onSubmit: (form: FormData) => Promise<ActionResult | void>
  children: React.ReactNode
}

/** A button that opens a form. The form stays open, with its input, when the action fails. */
export function FormDialog(props: FormDialogProps) {
  const { trigger, triggerProps, title, submitLabel, danger, success, onSubmit, children } = props
  const [open, setOpen] = useState(false)
  const [error, setError] = useState('')
  const [pending, startTransition] = useTransition()

  return (
    <Dialog.Root
      role={danger ? 'alertdialog' : 'dialog'}
      open={open}
      onOpenChange={(e) => {
        if (pending) return
        setOpen(e.open)
        setError('')
      }}
      lazyMount
      unmountOnExit
    >
      <Dialog.Trigger asChild>
        <Button size="sm" {...triggerProps}>
          {trigger}
        </Button>
      </Dialog.Trigger>
      <Dialog.Content>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            // A dialog inside another form must not submit that one too.
            e.stopPropagation()
            const form = new FormData(e.currentTarget)
            startTransition(async () => {
              let res: ActionResult | void
              try {
                res = await onSubmit(form)
              } catch (err) {
                // Next.js redirects by throwing.
                if (err && typeof err === 'object' && 'digest' in err && String(err.digest).startsWith('NEXT_')) throw err
                res = { error: 'Cannot reach the admin server. Try again.' }
              }
              if (res?.error) {
                setError(res.error)
                return
              }
              setOpen(false)
              if (success) toast.success({ title: success })
            })
          }}
        >
          <Dialog.Header>
            <Dialog.Title>{title}</Dialog.Title>
          </Dialog.Header>
          <Dialog.Body>
            <Stack gap="4">
              {error && (
                <Alert.Root status="error" size="sm">
                  <Alert.Indicator />
                  <Alert.Title>{error}</Alert.Title>
                </Alert.Root>
              )}
              {children}
            </Stack>
          </Dialog.Body>
          <Dialog.Footer>
            <Button type="button" variant="ghost" disabled={pending} onClick={() => setOpen(false)}>
              Cancel
            </Button>
            <Button type="submit" variant="solid" colorPalette={danger ? 'red' : undefined} loading={pending}>
              {submitLabel}
            </Button>
          </Dialog.Footer>
        </form>
        <Dialog.CloseButton disabled={pending} />
      </Dialog.Content>
    </Dialog.Root>
  )
}
