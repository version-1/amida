// Executable examples over already finalized results. No Action is invoked.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { parse } from 'yaml'

const load = file => parse(readFileSync(new URL(file, import.meta.url), 'utf8')).root
const loop = load('loop.json')
const review = load('review.yaml')

function checkLinks(graph) {
  const ids = new Set(graph.nodes.map(node => node.id))
  if (ids.size !== graph.nodes.length) throw Error('duplicate')
  const targets = [graph.start, ...(graph.edges ?? []).flatMap(e => [e.from, e.to])]
  const refs = Object.values(graph.publish)
  for (const edge of graph.edges ?? []) {
    if (edge.condition) refs.push(edge.condition.ref)
  }
  for (const node of graph.nodes) {
    refs.push(...Object.values(node.input ?? {}))
    if (node.join) targets.push(node.join.fork)
    if (node.action.inline) checkLinks(node.action.inline)
  }
  for (const ref of refs) {
    if (typeof ref === 'string' && ref.startsWith('${nodes.')) {
      targets.push(ref.split('.')[1].split('[')[0])
    }
  }
  if (targets.some(id => !ids.has(id))) throw Error('unknown node')
}

test('resolve control links locally, including nested graphs', () => {
  checkLinks(loop)
  checkLinks(review)
  for (const change of [
    g => { g.start = 'missing' },
    g => { g.edges[0].to = 'missing' },
    g => { g.nodes[3].join.fork = 'missing' },
    g => { g.edges[4].condition.ref = '${nodes.missing.output}' },
    g => { g.nodes[6].action.inline.publish.value = '${nodes.write.output}' },
    g => { g.nodes[6].action.inline.start = 'write' }
  ]) {
    const graph = structuredClone(review)
    change(graph)
    assert.throws(() => checkLinks(graph), /unknown node/)
  }
  assert.throws(() => checkLinks({ ...loop, nodes: [...loop.nodes, ...loop.nodes] }), /duplicate/)
})

function project(value, keys) {
  for (const key of keys) {
    if (value == null || !Object.hasOwn(value, key)) throw Error('unavailable')
    value = value[key]
  }
  return value
}

function resolve(ref, { input, nodes }) {
  const [source, target, ...keys] = ref.slice(2, -1).split('.')
  if (source === 'input') return target ? project(input, [target, ...keys]) : input
  const [id, selector] = target.replace(']', '').split('[')
  const results = nodes[id] ?? []
  if (!results.length) throw Error('unavailable')
  if (!selector && results.length > 1) throw Error('ambiguous')
  if (selector === 'all') return results.map(result => project(result, keys))
  const index = selector === 'latest' ? -1 : Number(selector ?? 1) - 1
  return project(results.at(index), keys)
}

function destinations(graph, id, status, state, policy) {
  if (status === 'failure' && policy === 'fail_fast') return []
  const fallback = policy === 'continue' ? 'always' : 'success'
  return graph.edges.filter(edge => {
    const trigger = edge.trigger ?? fallback
    if (edge.from !== id || ![status, 'always'].includes(trigger)) return false
    if (!edge.condition) return true
    const { ref, op, value } = edge.condition
    const actual = resolve(ref, state)
    if (typeof actual === 'object' && actual !== null) throw Error('non-scalar')
    return op === 'eq' ? actual === value : actual !== value
  }).map(edge => edge.to).sort()
}

const answer = approved => ({ output: { approved } })
const history = { nodes: { ask: [answer(false), answer(true)] } }

test('completion order, one-based indexing and projection per result', () => {
  const { first, last, answers } = loop.publish
  assert.deepEqual(resolve(first, history), { approved: false })
  assert.deepEqual(resolve(last, history), { approved: true })
  assert.deepEqual(resolve(answers, history), [false, true])
  assert.throws(() => resolve('${nodes.ask.output}', history), /ambiguous/)
  assert.throws(() => resolve('${nodes.ask[3].output}', history), /unavailable/)
  assert.throws(() => resolve(answers, { nodes: {} }), /unavailable/)
  assert.throws(() => resolve(answers, { nodes: { ask: [answer(true), {}] } }), /unavailable/)
})

test('ne reads latest, eq never coerces, missing values are errors', () => {
  assert.deepEqual(destinations(loop, 'ask', 'success', history), [])
  assert.deepEqual(destinations(loop, 'ask', 'success', { nodes: { ask: [answer(false)] } }), ['ask'])
  const decide = value => destinations(review, 'approve', 'success', { nodes: { approve: [answer(value)] } })
  assert.deepEqual(decide(true), ['archive', 'cleanup'])
  assert.deepEqual(decide('true'), ['cleanup'])
  assert.deepEqual(decide(null), ['cleanup'])
  assert.throws(() => decide([]), /non-scalar/)
  assert.throws(() => destinations(review, 'approve', 'success', { nodes: {} }), /unavailable/)
})

test('explicit trigger wins and skips condition evaluation on mismatch', () => {
  const graph = { ...review, edges: [...review.edges, { from: 'approve', to: 'notify' }] }
  const fail = policy => destinations(graph, 'approve', 'failure', { nodes: {} }, policy)
  assert.deepEqual(fail(review.nodes[3].on_failure), ['audit', 'cleanup', 'notify'])
  assert.deepEqual(fail('stop_branch'), ['audit', 'cleanup'])
  assert.deepEqual(fail('fail_fast'), [])
  for (const policy of ['stop_branch', 'continue', 'fail_fast']) {
    const state = { nodes: { approve: [answer(true)] } }
    assert.deepEqual(destinations(graph, 'approve', 'success', state, policy),
      ['archive', 'cleanup', 'notify'])
  }
})
