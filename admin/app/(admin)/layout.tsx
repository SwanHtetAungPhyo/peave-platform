import { Shell } from '@/components/admin/shell'

// Every page reads the session from a cookie and asks the gateway, which checks it.
export default function AdminLayout({ children }: { children: React.ReactNode }) {
  return <Shell>{children}</Shell>
}
