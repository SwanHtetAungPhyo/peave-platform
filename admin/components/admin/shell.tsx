'use client'

import NextLink from 'next/link'
import { usePathname } from 'next/navigation'

import { Flex, Heading } from '@chakra-ui/react'
import { LuKeyRound, LuLogOut, LuMenu, LuMoon, LuUser, LuUsers } from 'react-icons/lu'

import { logout } from '@/app/actions'
import { useColorMode } from '@/components/setup/color-mode/color-mode'
import { AppShell } from '@/components/ui/app-shell'
import { IconButton } from '@/components/ui/icon-button'
import { Sidebar } from '@/components/ui/sidebar'

const links = [
  { href: '/teams', label: 'Teams', icon: LuUsers },
  { href: '/users', label: 'Users', icon: LuUser },
  { href: '/keys', label: 'API keys', icon: LuKeyRound },
]

export function Shell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname()
  const { toggleColorMode } = useColorMode()

  return (
    <Sidebar.Provider>
      <AppShell
        height="100dvh"
        sidebar={
          <>
            <Sidebar.Backdrop />
            <Sidebar.Root width="240px">
              <Sidebar.Header>
                <Heading as="p" size="sm" px="2">
                  Gateway admin
                </Heading>
              </Sidebar.Header>
              <Sidebar.Body as="nav" aria-label="Main">
                <Sidebar.Group>
                  <Sidebar.GroupContent>
                    {links.map(({ href, label, icon: Icon }) => {
                      const active = pathname.startsWith(href)
                      return (
                        <Sidebar.NavItem key={href}>
                          <Sidebar.NavButton asChild role="link" active={active}>
                            <NextLink href={href} aria-current={active ? 'page' : undefined}>
                              <Icon /> {label}
                            </NextLink>
                          </Sidebar.NavButton>
                        </Sidebar.NavItem>
                      )
                    })}
                  </Sidebar.GroupContent>
                </Sidebar.Group>
              </Sidebar.Body>
              <Sidebar.Footer>
                <Sidebar.Group>
                  <Sidebar.GroupContent>
                    <Sidebar.NavItem>
                      <Sidebar.NavButton asChild onClick={toggleColorMode}>
                        <button type="button">
                          <LuMoon /> Light or dark
                        </button>
                      </Sidebar.NavButton>
                    </Sidebar.NavItem>
                    <Sidebar.NavItem>
                      <Sidebar.NavButton asChild onClick={() => void logout()}>
                        <button type="button">
                          <LuLogOut /> Sign out
                        </button>
                      </Sidebar.NavButton>
                    </Sidebar.NavItem>
                  </Sidebar.GroupContent>
                </Sidebar.Group>
              </Sidebar.Footer>
            </Sidebar.Root>
          </>
        }
      >
        <Flex hideFrom="md" align="center" gap="2" px="3" py="2" borderBottomWidth="1px">
          <Sidebar.Trigger asChild>
            <IconButton aria-label="Open menu" variant="ghost" size="sm">
              <LuMenu />
            </IconButton>
          </Sidebar.Trigger>
          <Heading as="p" size="sm">
            Gateway admin
          </Heading>
        </Flex>
        {children}
      </AppShell>
    </Sidebar.Provider>
  )
}
