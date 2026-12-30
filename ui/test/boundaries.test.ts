// @vitest-environment node
import { readFileSync, readdirSync } from 'node:fs'
import { resolve, relative } from 'node:path'
import ts from 'typescript'
import { expect, test } from 'vitest'

test('production modules stay inside ui and never inject raw HTML or inline styles', () => {
  const violations: string[] = []
  for (const file of readdirSync('src', { recursive: true, encoding: 'utf8' })) {
    if (!/\.tsx?$/.test(file)) continue
    const path = resolve('src', file)
    const source = ts.createSourceFile(path, readFileSync(path, 'utf8'), ts.ScriptTarget.Latest, true)
    function visit(node: ts.Node) {
      if (ts.isJsxAttribute(node) && ['dangerouslySetInnerHTML', 'style'].includes(node.name.getText(source))) {
        violations.push(file + ': ' + node.name.getText(source))
      }
      if (ts.isStringLiteral(node) && (ts.isImportDeclaration(node.parent) ||
        ts.isExportDeclaration(node.parent) || ts.isCallExpression(node.parent) &&
          node.parent.expression.kind === ts.SyntaxKind.ImportKeyword)) {
        const spec = node.text
        if (spec.startsWith('.') ? relative(resolve('src'), resolve(path, '..', spec)).startsWith('..')
          : !['react', 'react-dom/client'].includes(spec)) violations.push(file + ': ' + spec)
      }
      ts.forEachChild(node, visit)
    }
    visit(source)
  }
  expect(violations).toEqual([])
})
