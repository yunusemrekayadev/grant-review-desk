import { useCallback, useEffect, useState, type FormEvent, type MouseEvent } from 'react'
import { createRoot } from 'react-dom/client'
import { ArrowRight, ArrowUpRight, Check, CircleAlert, ClipboardList, Clock3, Files, Folder, History, LayoutGrid, LogOut, Plus, Search, ShieldCheck } from 'lucide-react'
import { DetailView } from './DetailView'
import { Activity, Dialog, message, Tag } from './components'
import { textFor, type Copy } from './copy'
import { api, categories, filterItems, formatMoney, recordTitle, RequestError, stageOrder, type Application, type Locale, type Session, type View, type Workspace } from './model'
import './site.css'

type Route = { locale: Locale; view: View; app: string }
type Notice = 'createdNotice' | 'assignedNotice' | 'uploadedNotice' | 'draftNotice' | 'submittedNotice' | 'decisionNotice'

function readRoute(): Route {
  const values = new URLSearchParams(window.location.search)
  const view = values.get('view')
  return {
    locale: window.location.pathname.startsWith('/en') ? 'en' : 'tr',
    view: view === 'applications' || view === 'audit' ? view : 'overview',
    app: values.get('app') ?? '',
  }
}
function href(route: Route) {
  const query = new URLSearchParams()
  if (route.view !== 'overview') query.set('view', route.view)
  if (route.app) query.set('app', route.app)
  return '/' + route.locale + (query.size ? '?' + query : '')
}

function initials(name: string) {
  return name.split(/\s+/).slice(0, 2).map(word => [...word][0]).join('')
}

function Queue({ items, locale, t, coordinator, open, compact }: {
  items: Application[]; locale: Locale; t: Copy; coordinator: boolean; open: (id: string) => void; compact?: boolean;
}) {
  const [query, setQuery] = useState('')
  const [status, setStatus] = useState('')
  const matches = filterItems(items, query, status, locale)

  return <section className="card queue">
    <div className="section-heading"><div><h2>{coordinator ? t.queue : t.assigned}</h2><p>{t.queueCopy}</p></div></div>
    <div className="filters">
      <label className="search"><Search size={17} aria-hidden /><span className="sr-only">{t.search}</span>
        <input type="search" placeholder={t.searchPlaceholder} value={query} onChange={event => setQuery(event.currentTarget.value)} />
      </label>
      <select aria-label={t.stageFilter} value={status} onChange={event => setStatus(event.currentTarget.value)}>
        <option value="">{t.allStages}</option>{stageOrder.map(value => <option key={value} value={value}>{t.stages[value]}</option>)}
      </select>
    </div>
    {matches.length ? <div className="table-wrap"><table>
      <caption className="sr-only">{t.applications}</caption>
      <thead><tr><th scope="col">{t.applications}</th><th scope="col" className={compact ? 'amount-compact' : ''}>{t.requested}</th><th scope="col">{t.overviewProgress}</th><th scope="col">{t.status}</th></tr></thead>
      <tbody>{matches.map(app => <tr key={app.id}>
        <td><div className="app-cell"><span className={'app-glyph ' + app.category}><Folder size={17} aria-hidden /></span>
          <div><button type="button" className="app-link" onClick={() => open(app.id)} aria-label={t.openApp + ' · ' + recordTitle(app, locale)}>
            {recordTitle(app, locale)} <ArrowUpRight size={13} aria-hidden />
          </button><small>{app.organization} · GR-{app.reference}</small></div>
        </div></td>
        <td className={compact ? 'amount-compact money' : 'money'}>{formatMoney(app.amount, locale)}</td>
        <td className="review-cell">{coordinator ? <span className="progress"><progress value={app.submitted} max={Math.max(1, app.assigned)} aria-label={t.overviewProgress + ' · GR-' + app.reference} /><span>{app.submitted}/{app.assigned}</span></span>
          : app.myReview === 'submitted' ? t.submitted : app.myReview === 'draft' ? t.draft : t.pending}</td>
        <td><Tag stage={app.stage} t={t} /></td>
      </tr>)}</tbody>
    </table></div> : <p className="empty">{t.emptyQueue}</p>}
  </section>
}

function CreateApplication({ t, close, complete }: { t: Copy; close: () => void; complete: (id: string) => void }) {
  const [busy, setBusy] = useState(false)
  const [issue, setIssue] = useState<unknown>()
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const data = new FormData(event.currentTarget)
    setIssue(undefined)
    setBusy(true)
    try {
      const values = Object.fromEntries(data.entries())
      const result = await api<{ id: string }>('/applications', 'POST', { ...values, amount: Number(values.amount) })
      complete(result.id)
    } catch (error) {
      setIssue(error)
    } finally {
      setBusy(false)
    }
  }
  return <Dialog title={t.newApp} close={close} t={t} busy={busy}>
    {!!issue && <p className="alert" role="alert">{message(issue, t)}</p>}
    <form className="form" onSubmit={submit}>
      <label htmlFor="new-title">{t.titleField}</label><input id="new-title" name="title" minLength={3} maxLength={140} required />
      <label htmlFor="new-title-tr">{t.titleTr} <span>({t.optional})</span></label><input id="new-title-tr" name="titleTr" maxLength={140} />
      <label htmlFor="new-organization">{t.organization}</label><input id="new-organization" name="organization" minLength={2} maxLength={120} required />
      <div className="form-cols"><div><label htmlFor="category">{t.category}</label><select id="category" name="category">
        {categories.map(value => <option key={value} value={value}>{t.categories[value]}</option>)}</select></div>
        <div><label htmlFor="new-amount">{t.amount}</label><input id="new-amount" name="amount" inputMode="numeric" type="number" min={1} max={100000000} step={1} required /></div></div>
      <label htmlFor="new-summary">{t.summaryField}</label><textarea name="summary" id="new-summary" rows={3} minLength={12} maxLength={3000} required />
      <label htmlFor="new-summary-tr">{t.summaryTr} <span>({t.optional})</span></label><textarea name="summaryTr" id="new-summary-tr" rows={2} maxLength={3000} />
      <button className="button primary" type="submit" disabled={busy}>{busy ? t.saving : t.create}</button>
    </form>
  </Dialog>
}

function App() {
  const [route, setRoute] = useState(readRoute)
  const [session, setSession] = useState<Session>()
  const [workspace, setWorkspace] = useState<Workspace>()
  const [issue, setIssue] = useState<unknown>()
  const [notice, setNotice] = useState<Notice>()
  const [busy, setBusy] = useState(false)
  const [creating, setCreating] = useState(false)
  const t = textFor(route.locale)
  const coordinator = session?.user?.role === 'coordinator'

  function navigate(state: Partial<Route>, replace = false) {
    const next = { ...route, ...state }
    if (replace) window.history.replaceState({}, '', href(next))
    else window.history.pushState({}, '', href(next))
    setRoute(next)
  }

  useEffect(() => {
    const onPop = () => setRoute(readRoute())
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [])
  useEffect(() => {
    document.documentElement.lang = route.locale
    document.title = t.title
  }, [route.locale, t.title])

  const startup = useCallback(async (signal?: AbortSignal) => {
    try {
      setIssue(undefined)
      setSession(await api<Session>('/session', 'GET', undefined, signal))
    } catch (error) {
      if (!signal?.aborted) setIssue(error)
    }
  }, [])
  useEffect(() => {
    const request = new AbortController()
    void startup(request.signal)
    return () => request.abort()
  }, [startup])

  const refresh = useCallback(async (signal?: AbortSignal) => {
    try {
      setWorkspace(await api<Workspace>('/workspace', 'GET', undefined, signal))
    } catch (error) {
      if (signal?.aborted) return
      if (error instanceof RequestError && error.status === 401) {
        setSession(old => old && { ...old, user: null })
        setWorkspace(undefined)
      }
      setIssue(error)
    }
  }, [])
  const userID = session?.user?.id
  useEffect(() => {
    if (!userID) return
    const request = new AbortController()
    void refresh(request.signal)
    return () => request.abort()
  }, [userID, refresh])

  function open(id: string) { navigate({ app: id, view: 'applications' }) }
  function go(event: MouseEvent<HTMLAnchorElement>, state: Partial<Route>) {
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || event.button !== 0) return
    event.preventDefault()
    setNotice(undefined)
    navigate(state)
  }

  async function login(path: string, input: object) {
    if (busy) return
    setBusy(true)
    setIssue(undefined)
    try {
      const value = await api<Session>(path, 'POST', input)
      setSession(value)
      navigate({ view: route.app ? 'applications' : 'overview' }, true)
    } catch (error) {
      setIssue(error)
    } finally {
      setBusy(false)
    }
  }

  async function logout() {
    if (busy) return
    setBusy(true)
    try {
      await api('/session', 'DELETE')
      setSession(old => old && { ...old, user: null })
      setWorkspace(undefined)
      setIssue(undefined)
      setNotice(undefined)
      navigate({ view: 'overview', app: '' }, true)
    } catch (error) {
      setIssue(error)
    } finally {
      setBusy(false)
    }
  }

  async function changed(value: Notice) {
    setNotice(value)
    await refresh()
  }

  const nav = [
    { view: 'overview' as const, label: t.overview, icon: LayoutGrid },
    { view: 'applications' as const, label: coordinator ? t.applications : t.assigned, icon: Files },
    { view: 'audit' as const, label: coordinator ? t.audit : t.myActivity, icon: History },
  ]
  const rows = workspace?.applications ?? []
  const metrics = coordinator ? [
    { name: t.allApps, amount: rows.length, icon: Files, color: 'sage' },
    { name: t.inReview, amount: rows.filter(item => item.stage === 'review').length, icon: Clock3, color: 'amber' },
    { name: t.ready, amount: rows.filter(item => item.stage === 'ready').length, icon: ClipboardList, color: 'mint' },
    { name: t.finished, amount: rows.filter(item => item.decision).length, icon: Check, color: 'moss' },
  ] : [
    { name: t.assigned, amount: rows.length, icon: Files, color: 'sage' },
    { name: t.pendingMetric, amount: rows.filter(item => item.myReview !== 'submitted' && !item.decision).length, icon: Clock3, color: 'amber' },
    { name: t.submittedMetric, amount: rows.filter(item => item.myReview === 'submitted').length, icon: ClipboardList, color: 'mint' },
  ]

  return <div className={'desk-shell' + (!session?.user ? ' signed-out' : '')}>
    <a className="skip" href="#main">{t.skip}</a>
    <aside className="sidebar">
      <a className="brand" href={href({ ...route, app: '', view: 'overview' })} onClick={event => go(event, { app: '', view: 'overview' })}>
        <img src="/mark.svg" width="42" height="42" alt="" /><span>Grant Review <strong>Desk</strong></span>
      </a>
      {!!session?.user && <>
        <span className="nav-label">{t.workspace}</span>
        <nav aria-label={t.nav}>{nav.map(item => <a key={item.view} href={href({ ...route, view: item.view, app: '' })}
          aria-current={route.view === item.view ? 'page' : undefined} onClick={event => go(event, { view: item.view, app: '' })}>
          <item.icon size={19} aria-hidden />{item.label}
        </a>)}</nav>
        <div className="profile"><span aria-hidden className="initials">{initials(session.user.name)}</span>
          <div><strong>{session.user.name}</strong><small>{coordinator ? (route.locale === 'tr' ? 'Koordinatör' : 'Coordinator') : (route.locale === 'tr' ? 'Değerlendirici' : 'Reviewer')}</small></div>
          <button type="button" className="logout" aria-label={t.signOut} onClick={logout}><LogOut size={18} aria-hidden /></button>
        </div>
      </>}
    </aside>

    <div className="work">
      <header className="topbar">
        <span className="top-context">{t.title}</span>
        <div className="top-options">
          {session?.demo && <span className="demo"><span />{t.demo}</span>}
          <nav className="language" aria-label={t.language}>{(['tr', 'en'] as const).map(locale => <a key={locale}
            href={href({ ...route, locale })} lang={locale} hrefLang={locale} aria-current={route.locale === locale ? 'page' : undefined}
            onClick={event => go(event, { locale })}>{locale === 'tr' ? 'Türkçe' : 'English'}</a>)}</nav>
        </div>
      </header>

      <main id="main" className="main" tabIndex={-1}>
        <p className="sr-only" role="status">{notice ? t[notice] : ''}</p>
        {!!issue && <div className="alert" role="alert"><CircleAlert size={18} aria-hidden />{message(issue, t)}
          {!session && <button type="button" className="button secondary" onClick={() => void startup()}>{t.retry}</button>}</div>}
        {!session ? <p className="empty">{t.loading}</p> : !session.user ? <section className="card login">
          <span className="activity-icon"><ShieldCheck size={23} aria-hidden /></span>
          <h1>{t.loginTitle}</h1><p>{t.loginCopy}</p>
          <form className="form" onSubmit={event => {
            event.preventDefault()
            const data = new FormData(event.currentTarget)
            void login('/session', { email: data.get('email'), password: data.get('password') })
          }}>
            <label htmlFor="email">{t.email}</label><input id="email" name="email" type="email" autoComplete="username" required />
            <label htmlFor="password">{t.password}</label><input id="password" name="password" type="password" autoComplete="current-password" required />
            <button className="button primary" type="submit" disabled={busy}>{t.userLogin}<ArrowRight size={17} aria-hidden /></button>
          </form>
          {session.demo && <div className="demo-actions">
            <button type="button" className="button secondary" disabled={busy} onClick={() => void login('/session/demo', { role: 'coordinator' })}>{t.demoCoord}</button>
            <button type="button" className="button secondary" disabled={busy} onClick={() => void login('/session/demo', { role: 'reviewer' })}>{t.demoReview}</button>
          </div>}
        </section> : route.app ? <DetailView key={route.app + session.user.id} id={route.app} user={session.user} available={workspace?.reviewers ?? []}
          t={t} locale={route.locale} back={() => navigate({ view: 'applications', app: '' })} changed={changed} />
          : <>
            <div className="page-heading">
              <div><h1>{route.view === 'overview' ? t.welcome : nav.find(item => item.view === route.view)?.label}</h1>
                <p>{route.view === 'overview' ? (coordinator ? t.welcomeCopy : t.reviewerCopy) : route.view === 'applications' ? t.queueCopy : t.activityCopy}</p></div>
              {coordinator && route.view !== 'audit' && <button className="button primary" type="button" onClick={() => setCreating(true)}><Plus size={19} aria-hidden />{t.newApp}</button>}
            </div>
            {!workspace ? <p className="empty">{t.loading}</p> : route.view === 'overview' ? <>
              <section className="hero">
                <div className="hero-copy">
                  <h2>{coordinator ? t.hero : t.heroReviewer}</h2>
                  <p>{coordinator ? t.heroCopy : t.heroReviewerCopy}</p>
                  <a className="button hero-button" href={href({ ...route, view: 'applications' })} onClick={event => go(event, { view: 'applications' })}>
                    {t.openQueue}<ArrowRight size={17} aria-hidden />
                  </a>
                </div>
                <img src="/images/review-folders.webp" width="1150" height="767" alt="" fetchPriority="high" />
              </section>
              <div className={'metrics' + (coordinator ? '' : ' reviewer-metrics')}>{metrics.map(metric => <article className="card metric" key={metric.name}>
                <div><h2>{metric.name}</h2><strong>{metric.amount}</strong></div><span className={'metric-icon ' + metric.color}><metric.icon size={21} aria-hidden /></span>
              </article>)}</div>
              <div className="overview-grid">
                <Queue items={rows} locale={route.locale} t={t} coordinator={coordinator} open={open} compact />
                <section className="card activity">
                  <div className="section-heading"><div><h2>{t.activity}</h2><p>{t.activityCopy}</p></div></div>
                  <Activity events={workspace.events.slice(0, 5)} locale={route.locale} t={t} open={open} />
                  <a className="text-link audit-link" href={href({ ...route, view: 'audit' })} onClick={event => go(event, { view: 'audit' })}>{coordinator ? t.allActivity : t.myActivity}<ArrowRight size={16} aria-hidden /></a>
                </section>
              </div>
            </> : route.view === 'applications' ? <Queue items={rows} locale={route.locale} t={t} coordinator={coordinator} open={open} />
              : <section className="card full-activity"><Activity events={workspace.events} locale={route.locale} t={t} open={open} /></section>}
          </>}
      </main>
    </div>
    {creating && <CreateApplication t={t} close={() => setCreating(false)} complete={id => {
      setCreating(false); open(id); void changed('createdNotice')
    }} />}
  </div>
}

const root = document.getElementById('root')
if (!root) throw new Error('The workspace root is missing')
createRoot(root).render(<App />)
