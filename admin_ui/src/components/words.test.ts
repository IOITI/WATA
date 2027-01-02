// @vitest-environment node
import { readFileSync, readdirSync } from 'node:fs'
import { join, relative } from 'node:path'
import ts from 'typescript'
import { describe, expect, it } from 'vitest'

// What the pages say, read in their sources: rules of writing that no page holds by itself.

const SRC = join(import.meta.dirname, '..')

/** A name, a figure, a date: what a text leaves to be filled counts for about this. */
const FILLED = 10

const sources = readdirSync(SRC, { recursive: true, encoding: 'utf8' })
  .filter((name) => /\.tsx?$/.test(name) && !/\.test\.tsx?$/.test(name) && !name.startsWith('test/'))
  .map((name) => {
    const file = join(SRC, name)
    return ts.createSourceFile(relative(SRC, file), readFileSync(file, 'utf8'), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX)
  })

/** The texts a file keeps under a name of its own: `const NO_NEW_BAR = '…'`. */
function namedTexts(source: ts.SourceFile): Map<string, string> {
  const named = new Map<string, string>()
  for (const statement of source.statements) {
    if (!ts.isVariableStatement(statement)) continue
    for (const one of statement.declarationList.declarations) {
      if (ts.isIdentifier(one.name) && one.initializer && ts.isStringLiteralLike(one.initializer)) named.set(one.name.text, one.initializer.text)
    }
  }
  return named
}

/** An expression as it reads once drawn, the longer of two when it chooses. */
function asRead(node: ts.Node, named: Map<string, string>): string {
  const read = (one: ts.Node) => asRead(one, named)
  const longer = (one: string, other: string) => (one.length >= other.length ? one : other)
  if (ts.isStringLiteralLike(node)) return node.text
  if (ts.isTemplateExpression(node)) return node.head.text + node.templateSpans.map((span) => read(span.expression) + span.literal.text).join('')
  if (ts.isJsxText(node)) return node.text.replace(/\s+/g, ' ')
  if (ts.isJsxElement(node) || ts.isJsxFragment(node)) return node.children.map(read).join('')
  if (ts.isJsxExpression(node)) return node.expression ? read(node.expression) : ''
  if (ts.isParenthesizedExpression(node)) return read(node.expression)
  if (ts.isConditionalExpression(node)) return longer(read(node.whenTrue), read(node.whenFalse))
  if (ts.isBinaryExpression(node)) {
    if (node.operatorToken.kind === ts.SyntaxKind.PlusToken) return read(node.left) + read(node.right)
    // `shown && <…>`, `said ?? '…'`
    return node.operatorToken.kind === ts.SyntaxKind.AmpersandAmpersandToken ? read(node.right) : longer(read(node.left), read(node.right))
  }
  if (ts.isIdentifier(node)) return node.text === 'undefined' ? '' : (named.get(node.text) ?? 'x'.repeat(FILLED))
  if (ts.isPropertyAccessExpression(node) || ts.isElementAccessExpression(node) || ts.isCallExpression(node)) return 'x'.repeat(FILLED)
  return ''
}

/** Every node of the pages, with its file. */
function every(visit: (node: ts.Node, source: ts.SourceFile) => void) {
  for (const source of sources) {
    const walk = (node: ts.Node) => {
      visit(node, source)
      ts.forEachChild(node, walk)
    }
    walk(source)
  }
}

/** Every piece of text of the pages as it is written, and whether a value filled in comes right before it. */
function everyText(visit: (text: string, filledBefore: boolean, place: string) => void) {
  every((node, source) => {
    // What the runner of the scripts says is part of what makes a run stale: it is left as it is.
    if (source.fileName.startsWith('features/ta/engine/')) return
    if (ts.isStringLiteralLike(node) || ts.isTemplateHead(node)) visit(node.text, false, placeOf(node, source))
    if (ts.isTemplateMiddleOrTemplateTail(node)) visit(node.text, true, placeOf(node, source))
    if (ts.isJsxText(node)) {
      const beside = node.parent.children
      const before = beside[beside.indexOf(node) - 1]
      visit(node.text, before !== undefined && ts.isJsxExpression(before), placeOf(node, source))
    }
  })
}

const placeOf = (node: ts.Node, source: ts.SourceFile) =>
  `${source.fileName}:${source.getLineAndCharacterOfPosition(node.getStart(source)).line + 1}`

describe('what the pages say', () => {
  it('describes a page or a panel in one short sentence: the guide says the rest', () => {
    // What is about to happen is said in full before it does.
    const CONFIRMATIONS = ['ConfirmAction', 'ConfirmLiveAction']
    const long: string[] = []
    let read = 0
    every((node, source) => {
      const given = ts.isJsxAttribute(node) || ts.isPropertyAssignment(node) ? node : null
      if (!given?.initializer || given.name.getText(source) !== 'description') return
      if (ts.isJsxAttribute(given) && CONFIRMATIONS.includes(given.parent.parent.tagName.getText(source))) return
      read += 1
      const words = asRead(given.initializer, namedTexts(source)).trim()
      if (words.length > 130) long.push(`${placeOf(given, source)} (${words.length}): ${words}`)
    })
    expect(read).toBeGreaterThan(400)
    expect(long).toEqual([])
  })

  it('writes a percentage without a space, "95%", and a count with its noun, "3 trades"', () => {
    const spaced: string[] = []
    const between: string[] = []
    let read = 0
    everyText((text, filledBefore, place) => {
      read += 1
      if (/\d %/.test(text) || (filledBefore && /^ %/.test(text))) spaced.push(`${place}: ${text.trim()}`)
      if (/[a-z]\((s|es)\)/.test(text)) between.push(`${place}: ${text.trim()}`)
    })
    expect(read).toBeGreaterThan(20_000)
    expect(spaced, 'formatPercent of ioiti-ui, or typedPercent and withUnit of lib/percent').toEqual([])
    expect(between, 'plural of lib/plural').toEqual([])
  })

  it('draws every link of a text or a list as ioiti-ui does: none is underlined by hand', () => {
    // A day of a calendar is a cell first: its figure is underlined under the pointer, to say that it leads somewhere.
    const CELLS = ['features/failures/CausePage.tsx', 'features/market/MarketCalendarPage.tsx', 'features/marketDays/MarketDaysPage.tsx']
    const byHand: string[] = []
    let read = 0
    every((node, source) => {
      if (!ts.isJsxOpeningElement(node) && !ts.isJsxSelfClosingElement(node)) return
      const tag = node.tagName.getText(source)
      // A ButtonLink has the looks of a button.
      if ((tag !== 'a' && !/Link$/.test(tag)) || tag === 'ButtonLink') return
      read += 1
      const look = node.attributes.properties.find((one) => ts.isJsxAttribute(one) && one.name.getText(source) === 'className')
      if (!look || CELLS.includes(source.fileName)) return
      // Its classes as they are written there, and those it takes from a name of the file.
      const named = namedTexts(source)
      const classes = look.getText(source).replace(/\b[A-Za-z_]+\b/g, (word) => named.get(word) ?? word)
      if (/(^|[\s'"`:])underline\b/.test(classes)) byHand.push(`${placeOf(node, source)}: ${tag}`)
    })
    expect(read).toBeGreaterThan(200)
    expect(byHand, 'TextLink of ioiti-ui: in a sentence as it is, in a list with variant="hover", "View all" with variant="quiet"').toEqual([])
  })
})
