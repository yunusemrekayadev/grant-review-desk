export type Locale = 'tr' | 'en'
export type Role = 'coordinator' | 'reviewer'
export type Stage = 'intake' | 'review' | 'ready' | 'approved' | 'declined'
export const categories = ['education', 'environment', 'community', 'arts'] as const
export type Category = typeof categories[number]
export type View = 'overview' | 'applications' | 'audit'
export type EventKind = 'application_created' | 'reviewer_assigned' | 'review_submitted' | 'attachment_added' | 'decision_approved' | 'decision_declined'
export interface User { id: string; name: string; role: Role }
export interface Session { user: User | null; demo: boolean }
export interface Application {
  id: string
  reference: number
  title: string
  titleTr: string
  organization: string
  category: Category
  amount: number
  summary: string
  summaryTr: string
  createdAt: string
  decision: '' | 'approved' | 'declined'
  decisionNote: string
  assigned: number
  submitted: number
  stage: Stage
  myReview: '' | 'pending' | 'draft' | 'submitted'
}
export interface Scores {
  impact: number | null
  feasibility: number | null
  budget: number | null
  notes: string
}
export interface Review extends Scores { reviewerId: string; name: string; submittedAt: string | null }
export interface Attachment { id: string; filename: string; type: string; size: number }
export interface AuditEvent {
  id: number
  applicationId: string
  title: string
  titleTr: string
  action: EventKind
  actor: string
  createdAt: string
}
export interface Workspace { user: User; applications: Application[]; reviewers: User[]; events: AuditEvent[] }
export interface Detail { application: Application; reviews: Review[]; attachments: Attachment[]; events: AuditEvent[] }

export const stageOrder = ['intake', 'review', 'ready', 'approved', 'declined'] as const
export const dimensions = ['impact', 'feasibility', 'budget'] as const
export const emptyScores: Scores = { impact: null, feasibility: null, budget: null, notes: '' }

export function recordTitle(value: { title: string; titleTr: string }, locale: Locale) {
  return locale === 'tr' && value.titleTr ? value.titleTr : value.title
}

export function formatMoney(value: number, locale: Locale) {
  return new Intl.NumberFormat(locale === 'tr' ? 'tr-TR' : 'en-GB', {
    style: 'currency', currency: 'TRY', maximumFractionDigits: 0,
  }).format(value)
}

export function formatDate(value: string, locale: Locale) {
  return new Intl.DateTimeFormat(locale === 'tr' ? 'tr-TR' : 'en-GB', {
    day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', timeZone: 'Europe/Istanbul',
  }).format(new Date(value))
}

export function filterItems(items: Application[], input: string, status: string, locale: Locale) {
  const text = input.trim().toLocaleLowerCase(locale)
  return items.filter(app => (!status || app.stage === status) && (
    !text || [app.title, app.titleTr, app.organization, 'GR-' + app.reference].some(value => value.toLocaleLowerCase(locale).includes(text))
  ))
}

export class RequestError extends Error {
  constructor(readonly code: string, readonly status: number) { super(code) }
}

export async function api<T>(path: string, method = 'GET', payload?: object, signal?: AbortSignal): Promise<T> {
  const body = payload instanceof FormData ? payload : payload ? JSON.stringify(payload) : undefined
  const headers: Record<string, string> = {}
  if (method !== 'GET') headers['X-Desk-Request'] = '1'
  if (typeof body === 'string') headers['Content-Type'] = 'application/json'
  const response = await fetch('/api' + path, { method, body, headers, signal })
  if (!response.ok) {
    const error: { code?: string } = await response.json().catch(() => ({}))
    throw new RequestError(error.code ?? 'service', response.status)
  }
  if (response.status === 204) return undefined as T
  return response.json() as Promise<T>
}
