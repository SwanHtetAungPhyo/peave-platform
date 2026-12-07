'use client'

import { useState } from 'react'
import { useServerInsertedHTML } from 'next/navigation'

import createCache from '@emotion/cache'
import { CacheProvider } from '@emotion/react'

/**
 * Sends Chakra's styles in the page head. Without it Emotion writes style tags
 * between the elements, and React then finds HTML it did not expect.
 */
export function EmotionRegistry({ children }: { children: React.ReactNode }) {
  const [{ cache, flush }] = useState(() => {
    const cache = createCache({ key: 'css' })
    cache.compat = true
    const insert = cache.insert
    let inserted: { name: string; global: boolean }[] = []
    cache.insert = (...args) => {
      const [selector, serialized] = args
      if (cache.inserted[serialized.name] === undefined) inserted.push({ name: serialized.name, global: !selector })
      return insert(...args)
    }
    const flush = () => {
      const names = inserted
      inserted = []
      return names
    }
    return { cache, flush }
  })

  useServerInsertedHTML(() => {
    const names = flush()
    if (names.length === 0) return null
    let css = ''
    const scoped: string[] = []
    const globals: { name: string; css: string }[] = []
    for (const { name, global } of names) {
      const style = cache.inserted[name]
      if (typeof style !== 'string') continue
      if (global) {
        globals.push({ name, css: style })
      } else {
        scoped.push(name)
        css += style
      }
    }
    return (
      <>
        {globals.map((g) => (
          <style key={g.name} data-emotion={`${cache.key}-global ${g.name}`} dangerouslySetInnerHTML={{ __html: g.css }} />
        ))}
        {css && <style data-emotion={`${cache.key} ${scoped.join(' ')}`} dangerouslySetInnerHTML={{ __html: css }} />}
      </>
    )
  })

  return <CacheProvider value={cache}>{children}</CacheProvider>
}
