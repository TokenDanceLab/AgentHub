// @vitest-environment node
import { readFileSync, readdirSync } from 'node:fs'
import { resolve, relative } from 'node:path'
import ts from 'typescript'
import { expect, test } from 'vitest'

const pkg = JSON.parse(readFileSync(resolve('package.json'), 'utf8')) as {
  dependencies?: Record<string, string>
}
const allowedPackages = new Set(Object.keys(pkg.dependencies ?? {}))

function isAllowedExternal(spec: string): boolean {
  if (spec.startsWith('@/')) return true
  if (spec.startsWith('@agenthub/')) return false
  if (allowedPackages.has(spec)) return true
  for (const dep of allowedPackages) {
    if (spec.startsWith(dep + '/')) return true
  }
  return false
}

test('production modules stay inside ui, forbid legacy app imports, and never inject raw HTML or inline styles', () => {
  const violations: string[] = []
  for (const file of readdirSync('src', { recursive: true, encoding: 'utf8' })) {
    if (!/\.tsx?$/.test(file)) continue
    const filePath = resolve('src', file)
    const source = ts.createSourceFile(filePath, readFileSync(filePath, 'utf8'), ts.ScriptTarget.Latest, true)
    function visit(node: ts.Node) {
      if (ts.isJsxAttribute(node) && ['dangerouslySetInnerHTML', 'style'].includes(node.name.getText(source))) {
        violations.push(file + ': forbidden JSX attribute ' + node.name.getText(source))
      }
      if (
        ts.isStringLiteral(node) &&
        (ts.isImportDeclaration(node.parent) ||
          ts.isExportDeclaration(node.parent) ||
          (ts.isCallExpression(node.parent) && node.parent.expression.kind === ts.SyntaxKind.ImportKeyword))
      ) {
        const spec = node.text
        if (spec.startsWith('.')) {
          if (relative(resolve('src'), resolve(filePath, '..', spec)).startsWith('..')) {
            violations.push(file + ': escapes ui/src via ' + spec)
          }
        } else if (!isAllowedExternal(spec)) {
          violations.push(file + ': disallowed package ' + spec)
        }
      }
      ts.forEachChild(node, visit)
    }
    visit(source)
  }
  expect(violations).toEqual([])
})
