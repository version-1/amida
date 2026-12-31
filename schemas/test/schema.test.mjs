import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import Ajv from 'ajv/dist/2020.js'
import { parse } from 'yaml'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')
const schema = JSON.parse(read('../workflow.schema.json'))
const ajv = new Ajv({ validateFormats: false, allowUnionTypes: true })
const valid = ajv.compile(schema)
const example = parse(read('review.yaml'))

test('Draft 2020-12 schema and both serializations', () => {
  assert.ok(ajv.validateSchema(schema))
  for (const doc of [example, JSON.parse(read('loop.json'))]) {
    assert.ok(valid(doc), ajv.errorsText(valid.errors))
  }
  assert.throws(() => parse('root: {}\nroot: {}'), /unique/)
})

for (const [name, change] of Object.entries({
  'missing root': (_, doc) => delete doc.root,
  'multiple roots': (g, doc) => { doc.root = [g, g] },
  'missing start': g => delete g.start,
  'empty nodes': g => { g.nodes = [] },
  'invalid input schema': g => { g.input.type = 'text' },
  'missing agent output': g => delete g.nodes[0].output,
  'two prompts': g => { g.nodes[0].action.prompt_file = 'review.md' },
  'unknown action': g => { g.nodes[1].action.type = 'shell' },
  'foreign field': g => { g.nodes[1].action.url = 'https://example.org' },
  'missing HTTP method': g => delete g.nodes[2].action.method,
  'zero wait': g => { g.nodes[3].action.wait_timeout_ms = 0 },
  'zero timeout': g => { g.timeout_ms = 0 },
  'zero attempts': g => { g.nodes[0].retry.max_attempts = 0 },
  'unknown error': g => { g.nodes[0].retry.errors = ['failed'] },
  'missing fork': g => delete g.nodes[3].join.fork,
  'cancel all': g => { g.nodes[3].join.remaining = 'cancel' },
  'unknown trigger': g => { g.edges[0].trigger = 'done' },
  'script condition': g => { g.edges[0].condition = 'true' },
  'unknown comparison': g => { g.edges[4].condition.op = 'like' },
  'missing version': g => delete g.nodes[4].action.shared.version,
  'floating range': g => { g.nodes[4].action.shared.version = 'v*' },
  'path escape': g => { g.nodes[4].action.shared.path = '../other.yaml' },
  'two graph sources': g => { g.nodes[4].action.inline = g.nodes[6].action.inline },
  'invalid child': g => delete g.nodes[6].action.inline.start,
  'empty artifact': g => { g.publish.report = { artifact_id: '' } },
  'secret value': g => { g.nodes[2].input.token.value = 'plaintext' },
  'publish secret': g => { g.publish.token = { secret: 'TOKEN' } },
  'zero index': g => { g.publish.report = '${nodes.write[0].output}' },
  'unknown selector': g => { g.publish.report = '${nodes.write[*].output}' }
})) {
  test('reject ' + name, () => {
    const doc = structuredClone(example)
    change(doc.root, doc)
    assert.equal(valid(doc), false)
  })
}

for (const join of [{ type: 'any', remaining: 'cancel' }, { type: 'each' }, {}]) {
  test('accept join ' + (join.type ?? 'default'), () => {
    const doc = structuredClone(example)
    doc.root.nodes[3].join = { fork: 'write', ...join }
    assert.ok(valid(doc), ajv.errorsText(valid.errors))
  })
}
