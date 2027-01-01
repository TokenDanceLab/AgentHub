// @vitest-environment node
import { readFileSync, readdirSync } from 'node:fs'
import { posix, relative, resolve } from 'node:path'
import ts from 'typescript'
import { expect, test } from 'vitest'

const pkg = JSON.parse(readFileSync(resolve('package.json'), 'utf8')) as {
  dependencies?: Record<string, string>
}
const allowedPackages = new Set(Object.keys(pkg.dependencies ?? {}))

const HEX_OR_FUNC_COLOR = /#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})(?![0-9a-fA-F_-])|\b(?:rgb|rgba|hsl|hsla)\s*\(/
const RAW_TAILWIND_PALETTE = /\b(?:bg|text|border|ring|fill|stroke|outline|decoration|accent|caret|from|via|to)-(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose|black|white)(?:-\d{2,3})?(?:\/\d{1,3})?\b/
const ICON_SIZE = /^icon(?:-(?:xs|sm|lg))?$/
const FORBIDDEN_COMPONENT_TARGETS = /^(?:lib\/(?:api|host|events)(?:\.ts)?|runtime\/|features\/)/
const FORBIDDEN_RUNTIME_TARGETS = /^(?:components\/|features\/|App(?:\.tsx)?$)/

function isAllowedExternal(spec: string): boolean {
  if (spec.startsWith('@/')) return true
  if (spec.startsWith('@agenthub/')) return false
  if (allowedPackages.has(spec)) return true
  for (const dep of allowedPackages) {
    if (spec.startsWith(dep + '/')) return true
  }
  return false
}

function toPosix(file: string): string {
  return file.replaceAll('\\', '/')
}

function resolveSrcTarget(relFile: string, spec: string): string | null {
  if (spec.startsWith('@/')) return spec.slice(2)
  if (!spec.startsWith('.')) return null
  return posix.normalize(posix.join(posix.dirname(relFile), spec))
}

function isTypeOnlyImport(node: ts.ImportDeclaration): boolean {
  const clause = node.importClause
  if (!clause) return false
  if (clause.isTypeOnly) return true
  if (clause.name) return false
  const bindings = clause.namedBindings
  if (!bindings || !ts.isNamedImports(bindings)) return false
  return bindings.elements.length > 0 && bindings.elements.every(el => el.isTypeOnly)
}

function auditTsSource(relFile: string, content: string): string[] {
  const file = toPosix(relFile)
  const filePath = resolve('src', file)
  const source = ts.createSourceFile(filePath, content, ts.ScriptTarget.Latest, true)
  const inComponents = file.startsWith('components/')
  const inRuntime = file.startsWith('runtime/')
  const inTypes = file.startsWith('types/')
  const isHostBridge = file === 'lib/host.ts'
  const violations: string[] = []

  function visit(node: ts.Node) {
    if (ts.isJsxAttribute(node) && ['dangerouslySetInnerHTML', 'style'].includes(node.name.getText(source))) {
      const attr = node.name.getText(source)
      const hint = attr === 'style'
        ? 'Fix: move styling to CSS classes backed by ui/src/styles/theme.css tokens.'
        : 'Fix: render untrusted content as plain text or safe React nodes.'
      violations.push(`${file}: forbidden JSX attribute ${attr}. ${hint}`)
    }

    if (
      (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) &&
      node.tagName.getText(source) === 'Button'
    ) {
      let iconButton = false
      let hasAccessibleName = false
      let hasSpread = false
      for (const prop of node.attributes.properties) {
        if (ts.isJsxSpreadAttribute(prop)) {
          hasSpread = true
          continue
        }
        const name = prop.name.getText(source)
        if (name === 'size' && prop.initializer && ts.isStringLiteral(prop.initializer) && ICON_SIZE.test(prop.initializer.text)) {
          iconButton = true
        }
        if (name === 'aria-label' || name === 'aria-labelledby') {
          hasAccessibleName = true
        }
      }
      if (iconButton && !hasAccessibleName && !hasSpread) {
        violations.push(`${file}: icon-only <Button size="icon*"> must set aria-label. Fix: add aria-label="..." so the icon needs no visible chrome text.`)
      }
    }

    if (
      ts.isStringLiteral(node) ||
      ts.isNoSubstitutionTemplateLiteral(node) ||
      ts.isTemplateHead(node) ||
      ts.isTemplateMiddle(node) ||
      ts.isTemplateTail(node)
    ) {
      const isImportSpec =
        ts.isImportDeclaration(node.parent) ||
        ts.isExportDeclaration(node.parent) ||
        (ts.isCallExpression(node.parent) && node.parent.expression.kind === ts.SyntaxKind.ImportKeyword)

      if (isImportSpec) {
        const spec = node.text
        if (spec.startsWith('.')) {
          if (relative(resolve('src'), resolve(filePath, '..', spec)).startsWith('..')) {
            violations.push(`${file}: escapes ui/src via ${spec}. Fix: keep all UI imports inside ui/src or declared package.json dependencies.`)
          }
        } else if (!isAllowedExternal(spec)) {
          violations.push(`${file}: disallowed package ${spec}. Fix: declare the dependency in ui/package.json or remove legacy imports.`)
        }

        const typeOnly =
          (ts.isImportDeclaration(node.parent) && isTypeOnlyImport(node.parent)) ||
          (ts.isExportDeclaration(node.parent) && node.parent.isTypeOnly)
        const target = resolveSrcTarget(file, spec)

        if (inComponents && target && !typeOnly && FORBIDDEN_COMPONENT_TARGETS.test(target)) {
          violations.push(
            `${file}: presentational component has runtime import "${spec}". Fix: keep ui/src/components/ free of API/runtime/host/feature state; pass data and callbacks via props or use "import type".`,
          )
        }
        if (inTypes && !typeOnly) {
          violations.push(
            `${file}: pure type module has runtime import "${spec}". Fix: keep ui/src/types/ free of runtime code and use "import type".`,
          )
        }
        if (inRuntime && !typeOnly) {
          if (spec === 'react' || spec.startsWith('react/') || spec === 'react-dom' || (target && FORBIDDEN_RUNTIME_TARGETS.test(target))) {
            violations.push(
              `${file}: framework-agnostic runtime imports UI module "${spec}". Fix: keep ui/src/runtime/ independent of React, components, and features.`,
            )
          }
        }
      } else {
        const colorMatch = HEX_OR_FUNC_COLOR.exec(node.text)
        if (colorMatch) {
          violations.push(
            `${file}: hardcoded color literal "${colorMatch[0]}". Fix: define or reuse a semantic token in ui/src/styles/theme.css.`,
          )
        }
        const paletteMatch = RAW_TAILWIND_PALETTE.exec(node.text)
        if (paletteMatch) {
          violations.push(
            `${file}: raw Tailwind palette class "${paletteMatch[0]}". Fix: map the color through @theme inline in ui/src/styles/theme.css (e.g. bg-scrim, text-muted-foreground).`,
          )
        }
      }
    }

    if (inComponents) {
      if (ts.isCallExpression(node) && ts.isIdentifier(node.expression) && node.expression.text === 'fetch') {
        violations.push(`${file}: direct fetch() inside ui/src/components/. Fix: perform network I/O in ui/src/lib/ or ui/src/features/ and pass props down.`)
      }
      if (ts.isNewExpression(node) && ts.isIdentifier(node.expression) && ['EventSource', 'WebSocket'].includes(node.expression.text)) {
        violations.push(`${file}: direct ${node.expression.text} inside ui/src/components/. Fix: subscribe in ui/src/lib/events.ts or feature hooks.`)
      }
    }

    if (!isHostBridge && ts.isPropertyAccessExpression(node) && ['mygo', '__mygo'].includes(node.name.text)) {
      violations.push(`${file}: direct host bridge access ".${node.name.text}". Fix: route desktop host IPC through ui/src/lib/host.ts.`)
    }

    ts.forEachChild(node, visit)
  }

  visit(source)
  return violations
}

function auditCssSource(relFile: string, content: string): string[] {
  const file = toPosix(relFile)
  if (file === 'styles/theme.css') return []
  const stripped = content.replace(/\/\*[\s\S]*?\*\//g, '')
  const violations: string[] = []
  for (const match of stripped.matchAll(/:([^;{}]+)[;}]/g)) {
    const value = match[1]
    const colorMatch = HEX_OR_FUNC_COLOR.exec(value)
    if (colorMatch) {
      violations.push(
        `${file}: hardcoded CSS color "${colorMatch[0]}". Fix: reference a CSS variable from ui/src/styles/theme.css (e.g. var(--surface), var(--border)).`,
      )
    }
  }
  return violations
}

test('production UI modules honor package, token SSOT, presentational, host-bridge and icon-a11y boundaries', () => {
  const violations: string[] = []
  for (const file of readdirSync('src', { recursive: true, encoding: 'utf8' })) {
    const rel = toPosix(file)
    if (rel.startsWith('assets/')) continue
    const filePath = resolve('src', rel)
    if (/\.tsx?$/.test(rel)) {
      violations.push(...auditTsSource(rel, readFileSync(filePath, 'utf8')))
    } else if (/\.css$/.test(rel)) {
      violations.push(...auditCssSource(rel, readFileSync(filePath, 'utf8')))
    }
  }
  expect(violations).toEqual([])
})

test('boundary checks reject negative fixtures with actionable fix hints', () => {
  expect(auditTsSource('features/demo.tsx', 'export const x = <div className="bg-black/55" />')).toEqual([
    expect.stringContaining('raw Tailwind palette class "bg-black/55"'),
  ])
  expect(auditTsSource('features/demo.tsx', 'export const x = "#ff0000"')).toEqual([
    expect.stringContaining('hardcoded color literal "#ff0000"'),
  ])
  expect(auditCssSource('features/demo.css', '.card { color: #123456; background: var(--surface); }')).toEqual([
    expect.stringContaining('hardcoded CSS color "#123456"'),
  ])
  expect(auditCssSource('features/demo.css', '#changes { background: color-mix(in srgb, var(--surface) 50%, transparent); }')).toEqual([])
  expect(auditTsSource('components/Bad.tsx', 'import { api } from "@/lib/api"\nexport const x = api')).toEqual([
    expect.stringContaining('presentational component has runtime import "@/lib/api"'),
  ])
  expect(auditTsSource('components/Good.tsx', 'import type { Repo } from "@/lib/api"\nexport type P = Repo')).toEqual([])
  expect(auditTsSource('components/BadFetch.tsx', 'export const f = () => fetch("/api/v1/snapshot")')).toEqual([
    expect.stringContaining('direct fetch() inside ui/src/components/'),
  ])
  expect(auditTsSource('features/BadHost.tsx', 'export const x = (window as any).mygo')).toEqual([
    expect.stringContaining('direct host bridge access ".mygo"'),
  ])
  expect(auditTsSource('features/BadIcon.tsx', 'export const x = <Button size="icon"><span/></Button>')).toEqual([
    expect.stringContaining('icon-only <Button size="icon*"> must set aria-label'),
  ])
  expect(auditTsSource('types/bad.ts', 'import { api } from "@/lib/api"\nexport const x = api')).toEqual([
    expect.stringContaining('pure type module has runtime import "@/lib/api"'),
  ])
  expect(auditTsSource('runtime/bad.ts', 'import { useState } from "react"\nexport const x = useState')).toEqual([
    expect.stringContaining('framework-agnostic runtime imports UI module "react"'),
  ])
  expect(auditTsSource('components/BadRuntime.tsx', 'import { createEngineClient } from "@/runtime/client"\nexport const x = createEngineClient')).toEqual([
    expect.stringContaining('presentational component has runtime import "@/runtime/client"'),
  ])
})
