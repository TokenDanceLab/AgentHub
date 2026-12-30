import { access, cp, rm } from 'node:fs/promises'

const source = new URL('../dist/', import.meta.url)
const target = new URL('../../engine/internal/server/ui/bundle/', import.meta.url)
await access(new URL('index.html', source))
await rm(target, { recursive: true, force: true })
await cp(source, target, { recursive: true })
