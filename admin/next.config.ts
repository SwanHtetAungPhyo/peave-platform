import type { NextConfig } from 'next'

const nextConfig: NextConfig = {
  // Allows importing Chakra from its index without bundling all of it.
  experimental: { optimizePackageImports: ['@chakra-ui/react'] },
  devIndicators: { position: 'bottom-right' },
  // The dev log would print the arguments, such as the password at sign-in.
  logging: { serverFunctions: false },
  async headers() {
    return [
      {
        source: '/:path*',
        headers: [
          { key: 'X-Frame-Options', value: 'DENY' },
          { key: 'X-Content-Type-Options', value: 'nosniff' },
          { key: 'Referrer-Policy', value: 'same-origin' },
        ],
      },
    ]
  },
}

export default nextConfig
