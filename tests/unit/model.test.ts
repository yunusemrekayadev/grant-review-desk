import assert from 'node:assert/strict'
import test from 'node:test'
import { filterItems, formatMoney, recordTitle, type Application } from '../../src/model'

const first: Application = {
  id: 'one', reference: 150, title: 'Youth Studio', titleTr: 'Gençlik Atölyesi', organization: 'Işık Derneği',
  amount: 12_000, category: 'arts', summary: 'An arts programme.', summaryTr: '', createdAt: '2027-01-02T13:00:00Z',
  decision: '', decisionNote: '', assigned: 2, submitted: 1, stage: 'review', myReview: '',
}

test('reads localized content with an original-language fallback', () => {
  assert.equal(recordTitle(first, 'tr'), 'Gençlik Atölyesi')
  assert.equal(recordTitle(first, 'en'), 'Youth Studio')
  assert.equal(recordTitle({ ...first, titleTr: '' }, 'tr'), 'Youth Studio')
})

test('combines reference, Turkish-aware search, and workflow state', () => {
  const all = [first, { ...first, id: 'two', reference: 151, stage: 'ready' as const }]
  assert.deepEqual(filterItems(all, 'ışık', 'review', 'tr'), [first])
  assert.equal(filterItems(all, 'gr-151', 'review', 'en').length, 0)
  assert.equal(filterItems(all, ' Youth ', 'ready', 'en')[0]?.id, 'two')
})

test('formats the requested grant amount in TRY for both locales', () => {
  assert.match(formatMoney(12000, 'en'), /12,000/)
  assert.match(formatMoney(12000, 'tr'), /12\.000/)
})
