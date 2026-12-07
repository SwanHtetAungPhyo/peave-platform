'use client'

import NextLink from 'next/link'

import { Provider } from '@/components/setup/provider/provider'
import { Toaster } from '@/components/ui/toaster'

import { EmotionRegistry } from './emotion-registry'

export function Providers({ children }: { children: React.ReactNode }) {
  return (
    <EmotionRegistry>
      <Provider linkComponent={NextLink}>
        {children}
        <Toaster />
      </Provider>
    </EmotionRegistry>
  )
}
