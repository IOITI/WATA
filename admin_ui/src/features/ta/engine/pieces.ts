// A compiled script cut into pieces, which Node's compiler makes fast.
//
// PineTS compiles a script into one function that runs all of it at each bar. V8,
// Node's engine, gives its best compiler no function of more than 61,440 bytes of
// bytecode (--max-optimized-bytecode-size), and past that size it waits until about a
// billion bytes of it have run, ten thousand bars of a long script, before it tries its
// second best. Until then the function stays in the slowest compiled form, and each
// branch it had never met sends all of it back there. The live Kernel VWAP script is
// one of 110,000 bytes.
//
// Cut into pieces, each one is compiled on its own after a few hundred bars, and sent
// back on its own. What runs is PineTS's own text, each statement in its place and once
// a bar, on the same context: only functions are put around groups of them.
//
// One thing runs less often: an input whose arguments are all written in the script.
// What it gives depends on them and on the values the run was given, neither of
// which changes from one bar to the next, so it is asked at the first bar and kept
// with the run's context. An input that reads a price (input.source, input) is asked
// at every bar as before.
//
// A script this cannot cut without a doubt runs as PineTS compiled it, and so does one
// of a single piece.

import { parseExpressionAt } from 'acorn'
import type { AnyNode, CallExpression, Expression, Pattern, SpreadElement, Statement, VariableDeclarator } from 'acorn'

/** A piece holds about this many nodes of the script's syntax tree: 1,500 to 3,000 ran the same, 300 and 6,000 slower. */
export const PIECE_NODES = 2_000

/** The names this adds to a script's function, and to its context. */
const MARK = '__wata'
const INPUTS = `${MARK}Inputs`

/** The inputs whose value is what the run was given, or their default: input.source and input() may read the bar's price. */
const KEPT_INPUTS = new Set(['bool', 'color', 'float', 'int', 'price', 'session', 'string', 'symbol', 'text_area', 'time', 'timeframe'])

interface Seen {
  /** The nodes of its syntax tree. */
  size: number
  /** Every name in it, a property's included: too many only makes a piece larger. */
  names: Set<string>
  /** It awaits, or returns from the script: it stays in the script's own function. */
  stays: boolean
}

/** What a statement of the script, or a group of them, reads and declares. */
interface Part extends Seen {
  text: string
  /** The names it declares for the statements after it. */
  declares: string[]
}

type Piece = Pick<Part, 'text' | 'size' | 'stays'>

/** Not a script this knows how to cut. */
class Uncut extends Error {}

const isNode = (value: unknown): value is AnyNode =>
  value !== null && typeof value === 'object' && typeof (value as { type?: unknown }).type === 'string'

/** Notes what a node and all it holds read; ``within`` a function of its own, whose returns and awaits are not the script's. */
function look(value: unknown, seen: Seen, within: boolean): void {
  if (Array.isArray(value)) {
    for (const one of value) look(one, seen, within)
    return
  }
  if (!isNode(value)) return
  seen.size += 1
  let inside = within
  switch (value.type) {
    case 'Identifier':
      seen.names.add(value.name)
      return
    case 'AwaitExpression':
    case 'YieldExpression':
    case 'ReturnStatement':
      if (!within) seen.stays = true
      break
    case 'ForOfStatement':
      if (value.await && !within) seen.stays = true
      break
    case 'VariableDeclaration':
      // Seen from the whole of the script's function, from wherever it is declared.
      if (value.kind === 'var' && !within) throw new Uncut('a var')
      break
    case 'ClassDeclaration':
      if (!within) throw new Uncut('a class')
      break
    case 'FunctionDeclaration':
    case 'FunctionExpression':
    case 'ArrowFunctionExpression':
      if (value.type === 'FunctionDeclaration' && !within) throw new Uncut('a function in a block')
      inside = true
      break
    default:
  }
  for (const held of Object.values(value)) if (held !== null && typeof held === 'object') look(held, seen, inside)
}

/** The names a declaration gives. */
function namesOf(pattern: Pattern): string[] {
  switch (pattern.type) {
    case 'Identifier':
      return [pattern.name]
    case 'ObjectPattern':
      return pattern.properties.flatMap((property) => namesOf(property.type === 'RestElement' ? property.argument : property.value))
    case 'ArrayPattern':
      return pattern.elements.flatMap((element) => (element === null ? [] : namesOf(element)))
    case 'AssignmentPattern':
      return namesOf(pattern.left)
    case 'RestElement':
      return namesOf(pattern.argument)
    default:
      throw new Uncut(`a declaration of ${pattern.type}`)
  }
}

/** Whether an argument is written in the script: a number, a text, one of the ``given`` names, a list or an object of them. */
function isWritten(node: Expression | SpreadElement | null, given: Set<string>): boolean {
  switch (node?.type) {
    case 'Literal':
      return true
    case 'Identifier':
      return node.name === 'undefined' || given.has(node.name)
    case 'UnaryExpression':
      return node.operator === '-' && isWritten(node.argument, given)
    case 'ArrayExpression':
      return node.elements.every((element) => isWritten(element, given))
    case 'ObjectExpression':
      return node.properties.every(
        (property) => property.type === 'Property' && property.kind === 'init' && !property.computed && !property.method && isWritten(property.value, given),
      )
    default:
      return false
  }
}

/** ``const <name> = input.<of>(...)``: the call, its name and what of input it asks; null for anything else. */
function inputOf(statement: Statement): { name: string; of: string; call: CallExpression } | null {
  if (statement.type !== 'VariableDeclaration' || statement.kind !== 'const' || statement.declarations.length !== 1) return null
  const { id, init } = statement.declarations[0] as VariableDeclarator
  if (id.type !== 'Identifier' || init?.type !== 'CallExpression') return null
  const callee = init.callee
  if (callee.type !== 'MemberExpression' || callee.computed || callee.object.type !== 'Identifier') return null
  if (callee.object.name !== 'input' || callee.property.type !== 'Identifier') return null
  return { name: id.name, of: callee.property.name, call: init }
}

/** Whether a statement only reads the run's context for the whole script: its names stay in sight of every piece. */
function opens(statement: Statement, parameter: string): boolean {
  if (statement.type !== 'VariableDeclaration' || statement.kind !== 'const') return false
  return statement.declarations.every(({ init }) => {
    const read = init?.type === 'LogicalExpression' && init.right.type === 'Literal' ? init.left : init
    return read?.type === 'MemberExpression' && !read.computed && read.object.type === 'Identifier' && read.object.name === parameter
  })
}

/**
 * The inputs asked once a run: each group ``const p1 = input.param(...); ...; const value = input.int(p1, ...)`` whose
 * arguments are all written in the script becomes one part, which asks PineTS at the run's first bar.
 */
function withInputsKept(parts: Part[], statements: Statement[]): Part[] {
  const readers = new Map<string, number>()
  for (const part of parts) for (const name of part.names) readers.set(name, (readers.get(name) ?? 0) + 1)
  const found: Part[] = []
  // The arguments declared just before, which an input may be made of.
  let group: Part[] = []
  let given = new Set<string>()
  const start = (at: Part[] = []) => {
    found.push(...at)
    group = []
    given = new Set()
  }
  statements.forEach((statement, index) => {
    const part = parts[index]
    const input = inputOf(statement)
    const written = input !== null && input.call.arguments.every((argument) => isWritten(argument, given))
    if (written && input.of === 'param') {
      group.push(part)
      given.add(input.name)
      return
    }
    const whole = [...group, part]
    // What it is made of is read by nothing else: every statement that names it is in the group.
    const alone = [...given].every((name) => readers.get(name) === whole.filter((one) => one.names.has(name)).length)
    if (!written || !KEPT_INPUTS.has(input.of) || !alone) {
      start(whole)
      return
    }
    const kept = `${INPUTS}.${input.name}`
    const call = part.text.slice(input.call.start - statement.start, input.call.end - statement.start)
    start([{
      text: [
        `let ${input.name} = ${kept};`,
        `if (${input.name} === undefined) {`,
        ...group.map((one) => one.text),
        `${input.name} = ${kept} = ${call};`,
        '}',
      ].join('\n'),
      size: whole.reduce((sum, one) => sum + one.size, 0),
      names: new Set(whole.flatMap((one) => [...one.names])),
      declares: [input.name],
      stays: false,
    }])
  })
  start(group)
  return found
}

/** The parts joined where nothing declared before is read after, then up to ``most`` nodes a piece. */
function joined(parts: Part[], most: number): Piece[] {
  const last = new Map<string, number>()
  parts.forEach((part, index) => {
    for (const name of part.names) last.set(name, index)
  })
  const pieces: Piece[] = []
  let open: Part[] = []
  let until = 0
  parts.forEach((part, index) => {
    open.push(part)
    for (const name of part.declares) until = Math.max(until, last.get(name) ?? index)
    if (until > index) return
    const size = open.reduce((sum, one) => sum + one.size, 0)
    const stays = open.some((one) => one.stays)
    const text = open.map((one) => one.text).join('\n')
    const before = pieces.at(-1)
    if (before && !before.stays && !stays && before.size + size <= most) {
      before.text += `\n${text}`
      before.size += size
    } else {
      pieces.push({ text, size, stays })
    }
    open = []
  })
  return pieces
}

/** The text of a compiled script cut into pieces of ``most`` nodes; null when it makes one, or is not one this knows how to cut. */
export function cutText(text: string, most = PIECE_NODES): string | null {
  try {
    const script = parseExpressionAt(text, 0, { ecmaVersion: 'latest' })
    if (script.type !== 'ArrowFunctionExpression' || script.body.type !== 'BlockStatement' || script.params.length !== 1) return null
    const [parameter] = script.params
    if (parameter.type !== 'Identifier') return null
    const head: string[] = []
    const functions: Part[] = []
    const statements: Statement[] = []
    const parts: Part[] = []
    for (const statement of script.body.body) {
      const own = text.slice(statement.start, statement.end)
      const seen: Seen = { size: 0, names: new Set(), stays: false }
      if (statement.type === 'FunctionDeclaration') {
        // A function is known from the first statement on, wherever it is written.
        look([statement.params, statement.body], seen, true)
        functions.push({ text: own, ...seen, declares: [statement.id.name] })
        continue
      }
      look(statement, seen, false)
      if (parts.length === 0 && opens(statement, parameter.name)) {
        head.push(own)
        continue
      }
      const declares = statement.type === 'VariableDeclaration' ? statement.declarations.flatMap(({ id }) => namesOf(id)) : []
      statements.push(statement)
      parts.push({ text: own, ...seen, declares })
    }
    // A function sees a name of the script's own function, not one a piece keeps to itself.
    const declared = new Set(parts.flatMap((part) => part.declares))
    if (functions.some((one) => [...one.names].some((name) => declared.has(name)))) return null
    if ([...functions, ...parts].some((part) => [...part.names].some((name) => name.startsWith(MARK)))) return null
    const pieces = joined(withInputsKept(parts, statements), most)
    if (pieces.length < 2) return null
    const body = [
      ...head,
      `const ${INPUTS} = ${parameter.name}.${INPUTS} || (${parameter.name}.${INPUTS} = {});`,
      ...functions.map((one) => one.text),
      ...pieces.flatMap((piece, index) => (piece.stays ? [] : [`const ${MARK}Piece${index} = () => {\n${piece.text}\n};`])),
      ...pieces.map((piece, index) => (piece.stays ? piece.text : `${MARK}Piece${index}();`)),
    ]
    return `${script.async ? 'async ' : ''}(${parameter.name}) => {\n${body.join('\n')}\n}`
  } catch (error) {
    if (error instanceof Uncut || error instanceof SyntaxError) return null
    throw error
  }
}

/** A script as PineTS compiled it, in pieces of ``most`` nodes: it gives what it gave. Itself when it is not cut. */
export function inPieces(script: Function, most = PIECE_NODES): Function {
  const text = cutText(Function.prototype.toString.call(script), most)
  if (text === null) return script
  try {
    // PineTS makes its own the same way, from text it has checked: only names of this module are added to it. What it
    // noted on the script goes along.
    return Object.assign((new Function(`return ${text};`) as () => Function)(), script)
  } catch (error) {
    if (error instanceof SyntaxError) return script
    throw error
  }
}
