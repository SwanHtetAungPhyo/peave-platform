import type { Metadata } from 'next'

import { LoginForm } from './login-form'

export const metadata: Metadata = { title: 'Sign in' }

export default async function LoginPage({ searchParams }: { searchParams: Promise<{ expired?: string }> }) {
  return <LoginForm expired={(await searchParams).expired !== undefined} />
}
