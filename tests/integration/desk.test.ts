import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import test from 'node:test'
import type { Attachment, Detail, Session, Workspace } from '../../src/model'

const base = process.env.DESK_TEST_URL ?? 'http://127.0.0.1:4192'
const fixture = Buffer.from('%PDF-1.4\n% Fictional grant supporting document\n%%EOF\n')
const randomTitle = () => 'Neighbourhood Grant ' + randomUUID().slice(0, 8)

function request(path: string, method = 'GET', body?: object, cookie?: string, extra?: Record<string, string>) {
  const headers: Record<string, string> = { ...extra }
  if (cookie) headers.cookie = cookie
  if (method !== 'GET') headers['X-Desk-Request'] = '1'
  if (body && !(body instanceof FormData)) headers['Content-Type'] = 'application/json'
  return fetch(base + '/api' + path, { method, headers, body: body instanceof FormData ? body : body ? JSON.stringify(body) : undefined })
}

async function signIn(role: 'coordinator' | 'reviewer' | 'reviewer2') {
  const response = await request('/session/demo', 'POST', { role })
  assert.equal(response.status, 200)
  const cookie = response.headers.get('set-cookie')
  assert.ok(cookie)
  assert.match(cookie, /HttpOnly/)
  assert.match(cookie, /SameSite=Strict/)
  const session = await response.json() as Session
  assert.ok(session.user)
  return { user: session.user, cookie: cookie.split(';')[0]! }
}

async function code(response: Response, status: number, value: string) {
  assert.equal(response.status, status)
  assert.equal((await response.json() as { code: string }).code, value)
}

async function load(id: string, cookie: string) {
  const response = await request('/applications/' + id, 'GET', undefined, cookie)
  assert.equal(response.status, 200)
  return await response.json() as Detail
}

function attachment(bytes: Buffer, name: string) {
  const body = new FormData()
  body.set('file', new Blob([Uint8Array.from(bytes)], { type: 'application/pdf' }), name)
  return body
}

test('password authentication, logout and origin checks use real session cookies', async () => {
  assert.equal((await request('/health')).status, 200)
  await code(await request('/workspace'), 401, 'sign_in_required')
  const badOrigin = await request('/session/demo', 'POST', { role: 'coordinator' }, undefined, { Origin: 'https://foreign.example' })
  await code(badOrigin, 403, 'forbidden')
  await code(await request('/session', 'POST', { email: 'maya@example.test', password: 'invalid' }), 401, 'credentials')
  const password = process.env.DESK_TEST_PASSWORD
  assert.ok(password, 'Set DESK_TEST_PASSWORD to the disposable seed password')
  const logged = await request('/session', 'POST', { email: 'maya@example.test', password })
  assert.equal(logged.status, 200)
  const cookie = logged.headers.get('set-cookie')?.split(';')[0]
  assert.ok(cookie)
  assert.equal((await request('/workspace', 'GET', undefined, cookie)).status, 200)
  assert.equal((await request('/session', 'DELETE', undefined, cookie)).status, 204)
  await code(await request('/workspace', 'GET', undefined, cookie), 401, 'sign_in_required')
})

test('assignments gate private S3 files, reviews stay independent and one concurrent decision wins', async () => {
  const [coordinator, deniz, leila] = await Promise.all([signIn('coordinator'), signIn('reviewer'), signIn('reviewer2')])
  const application = { title: randomTitle(), titleTr: '', organization: 'Sample Foundation', category: 'community', amount: 200000, summary: 'A fictional community project with local workshops.', summaryTr: '' }
  await code(await request('/applications', 'POST', application, deniz.cookie), 403, 'forbidden')
  const creation = await request('/applications', 'POST', application, coordinator.cookie)
  assert.equal(creation.status, 201)
  const { id } = await creation.json() as { id: string }
  const item = '/applications/' + id

  const wrongType = await request(item + '/attachments', 'POST', attachment(Buffer.from('plain text'), 'fake.pdf'), coordinator.cookie)
  await code(wrongType, 422, 'file_type')
  const upload = await request(item + '/attachments', 'POST', attachment(fixture, 'project-brief.pdf'), coordinator.cookie)
  assert.equal(upload.status, 201)
  const file = await upload.json() as Attachment
  const filePath = '/attachments/' + file.id
  await code(await request(filePath), 401, 'sign_in_required')
  await code(await request(filePath, 'GET', undefined, deniz.cookie), 404, 'not_found')
  await code(await request(item, 'GET', undefined, leila.cookie), 404, 'not_found')

  const mine = await request('/workspace', 'GET', undefined, deniz.cookie)
  assert.equal((await mine.json() as Workspace).applications.some(app => app.id === id), false)
  assert.equal((await request(item + '/assignments', 'POST', { reviewerId: deniz.user.id }, coordinator.cookie)).status, 204)
  const allowed = await request(filePath, 'GET', undefined, deniz.cookie)
  assert.equal(allowed.status, 200)
  assert.match(allowed.headers.get('content-disposition') ?? '', /^attachment; .*project-brief.pdf/)
  assert.match(allowed.headers.get('cache-control') ?? '', /no-store/)
  assert.deepEqual(Buffer.from(await allowed.arrayBuffer()), fixture)
  await code(await request(filePath, 'GET', undefined, leila.cookie), 404, 'not_found')
  assert.equal((await request(item + '/assignments', 'POST', { reviewerId: leila.user.id }, coordinator.cookie)).status, 204)
  await code(await request(item + '/assignments', 'POST', { reviewerId: leila.user.id }, coordinator.cookie), 409, 'already_assigned')

  const review = { impact: 4, feasibility: 5, budget: 3, notes: 'Confidential independent scoring notes' }
  await code(await request(item + '/decision', 'POST', { decision: 'approved', note: 'Early decision' }, coordinator.cookie), 409, 'reviews_pending')
  assert.equal((await request(item + '/review', 'PUT', { ...review, submit: false }, deniz.cookie)).status, 204)
  const draft = (await load(id, coordinator.cookie)).reviews.find(entry => entry.reviewerId === deniz.user.id)
  assert.equal(draft?.impact, null)
  assert.equal(draft?.notes, '')
  assert.equal((await load(id, deniz.cookie)).reviews[0]?.notes, review.notes)
  assert.deepEqual((await load(id, leila.cookie)).reviews.map(entry => entry.reviewerId), [leila.user.id])

  assert.equal((await request(item + '/review', 'PUT', { ...review, submit: true }, deniz.cookie)).status, 204)
  await code(await request(item + '/review', 'PUT', { ...review, submit: true }, deniz.cookie), 409, 'locked')
  assert.equal((await load(id, coordinator.cookie)).reviews.find(entry => entry.reviewerId === deniz.user.id)?.notes, review.notes)
  assert.deepEqual((await load(id, leila.cookie)).reviews.map(entry => entry.reviewerId), [leila.user.id])
  assert.equal((await request(item + '/review', 'PUT', { ...review, notes: 'Second reviewer findings', submit: true }, leila.cookie)).status, 204)

  const decisions = await Promise.all(['approved', 'declined'].map(decision =>
    request(item + '/decision', 'POST', { decision, note: 'Board reviewed all submitted assessments.' }, coordinator.cookie)))
  assert.deepEqual(decisions.map(response => response.status).sort(), [204, 409])
  const finished = await load(id, coordinator.cookie)
  assert.ok(['approved', 'declined'].includes(finished.application.stage))
  assert.equal(finished.events.filter(event => event.action.startsWith('decision_')).length, 1)
  assert.equal(finished.events.filter(event => event.action === 'review_submitted').length, 2)
  assert.ok(finished.events.some(event => event.action === 'attachment_added'))
})
