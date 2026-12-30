import { access, appendFile, cp, readFile, rm } from 'node:fs/promises'

const source = new URL('../dist/', import.meta.url)
const target = new URL('../../engine/internal/server/ui/bundle/', import.meta.url)
await access(new URL('index.html', source))
await rm(target, { recursive: true, force: true })
await cp(source, target, { recursive: true })

// Vite collects JS dependencies. Include the source-distributed controls,
// icons and font licenses alongside them in both embedded hosts.
const notices = [
  '../src/assets/lobe-icons.LICENSE',
  '../src/components/ui/LICENSE',
  '../src/components/ai-elements/LICENSE',
  '../node_modules/@fontsource-variable/inter/LICENSE',
  '../node_modules/@fontsource-variable/jetbrains-mono/LICENSE',
]
for (const path of notices) {
  const text = await readFile(new URL(path, import.meta.url), 'utf8')
  await appendFile(new URL('licenses.txt', target), '\n\n' + text.trim() + '\n')
}
