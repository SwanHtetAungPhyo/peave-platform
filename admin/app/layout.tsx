import type { Metadata } from 'next'

import { Providers } from './providers'

export const metadata: Metadata = {
  title: { default: 'Gateway admin', template: '%s · Gateway admin' },
  description: 'Manage the teams, users and API keys of the LLM gateway.',
  robots: { index: false, follow: false },
}

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" suppressHydrationWarning>
      <body>
        <Providers>{children}</Providers>
      </body>
    </html>
  )
}
