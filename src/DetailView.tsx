import { useEffect, useState, type FormEvent } from 'react'
import { ArrowLeft, Check, ClipboardCheck, Download, FileText, Paperclip, UserPlus } from 'lucide-react'
import { Activity, Dialog, message, Tag } from './components'
import type { Copy } from './copy'
import { api, dimensions, emptyScores, formatDate, formatMoney, recordTitle, type Detail, type Locale, type Scores, type User } from './model'

type Notice = 'assignedNotice' | 'uploadedNotice' | 'draftNotice' | 'submittedNotice' | 'decisionNotice'

export function DetailView({ id, user, available, locale, t, back, changed }: {
  id: string; user: User; available: User[]; locale: Locale; t: Copy; back: () => void; changed: (value: Notice) => Promise<void>;
}) {
  const [detail, setDetail] = useState<Detail>()
  const [issue, setIssue] = useState<unknown>()
  const [dialogError, setDialogError] = useState<unknown>()
  const [busy, setBusy] = useState(false)
  const [reviewer, setReviewer] = useState('')
  const [scores, setScores] = useState<Scores>(emptyScores)
  const [modal, setModal] = useState<'decision' | 'submit'>()
  const [decision, setDecision] = useState('approved')
  const [note, setNote] = useState('')
  const coordinator = user.role === 'coordinator'
  const url = '/applications/' + id

  function useDetail(value: Detail) {
    setDetail(value)
    if (!coordinator) {
      const own = value.reviews[0]
      setScores(own ? { impact: own.impact, feasibility: own.feasibility, budget: own.budget, notes: own.notes } : emptyScores)
    }
  }

  useEffect(() => {
    const request = new AbortController()
    api<Detail>(url, 'GET', undefined, request.signal).then(useDetail).catch(error => {
      if (!request.signal.aborted) setIssue(error)
    })
    return () => request.abort()
  // The parent keys this component by application ID and user access.
  }, [url, coordinator])

  async function command(path: string, method: string, payload: object, label: Notice, inDialog = false) {
    if (busy) return
    setBusy(true)
    setIssue(undefined)
    setDialogError(undefined)
    try {
      await api(url + path, method, payload)
      const updated = await api<Detail>(url)
      useDetail(updated)
      setReviewer('')
      setModal(undefined)
      await changed(label)
    } catch (error) {
      if (inDialog) setDialogError(error)
      else setIssue(error)
    } finally {
      setBusy(false)
    }
  }

  function assign(event: FormEvent) {
    event.preventDefault()
    if (reviewer) void command('/assignments', 'POST', { reviewerId: reviewer }, 'assignedNotice')
  }

  function upload(file: File | undefined) {
    if (!file) return
    const body = new FormData()
    body.append('file', file)
    void command('/attachments', 'POST', body, 'uploadedNotice')
  }

  function saveReview(submit: boolean) {
    void command('/review', 'PUT', { ...scores, submit }, submit ? 'submittedNotice' : 'draftNotice', submit)
  }

  if (!detail) return <div>
    <button className="back" type="button" onClick={back}><ArrowLeft size={17} aria-hidden />{t.back}</button>
    {issue ? <p className="alert" role="alert">{message(issue, t)}</p> : <p className="empty" role="status">{t.loading}</p>}
  </div>

  const item = detail.application
  const options = available.filter(person => !detail.reviews.some(review => review.reviewerId === person.id))
  const mine = detail.reviews[0]
  const readOnly = !!item.decision || !!mine?.submittedAt
  const anyMissing = dimensions.some(key => scores[key] === null)

  return <>
    <button className="back" type="button" onClick={back}><ArrowLeft size={17} aria-hidden />{t.back}</button>
    <div className="detail-heading">
      <div><p className="reference">GR-{item.reference} · {t.categories[item.category]}</p><h1>{recordTitle(item, locale)}</h1>
        <p>{item.organization} · {formatMoney(item.amount, locale)}</p></div>
      <Tag stage={item.stage} t={t} />
    </div>
    {!!issue && <p className="alert" role="alert">{message(issue, t)}</p>}
    <div className="detail-grid">
      <div className="detail-stack">
        <section className="card detail-card">
          <h2>{t.summary}</h2><p className="summary">{locale === 'tr' && item.summaryTr ? item.summaryTr : item.summary}</p>
        </section>
        <section className="card detail-card">
          <div className="section-heading"><div><h2>{t.files}</h2><p>{t.filesCopy}</p></div></div>
          {coordinator && !item.decision && <label className="button secondary file-button">
            <Paperclip size={17} aria-hidden />{t.upload}
            <input aria-label={t.upload} type="file" accept="application/pdf,image/png,image/jpeg" disabled={busy}
              onChange={event => { upload(event.currentTarget.files?.[0]); event.currentTarget.value = '' }} />
          </label>}
          {coordinator && !item.decision && <small className="hint">{t.fileHint}</small>}
          {detail.attachments.length ? <ul className="file-list">{detail.attachments.map(file => <li key={file.id}>
            <FileText size={18} aria-hidden /><span>{file.filename}<small>{Math.max(1, Math.round(file.size / 1024))} KB</small></span>
            <a className="text-link" href={'/api/attachments/' + file.id} aria-label={t.download + ' · ' + file.filename}><Download size={17} aria-hidden />{t.download}</a>
          </li>)}</ul> : <p className="empty">{t.noFiles}</p>}
        </section>
        {coordinator && <section className="card detail-card">
          <h2>{t.reviewers}</h2><p className="hint">{t.reviewersCopy}</p>
          {detail.reviews.length ? <ul className="review-list">{detail.reviews.map(review => <li key={review.reviewerId}>
            <div className="review-top"><strong>{review.name}</strong><span className={review.submittedAt ? 'pill done' : 'pill'}>{review.submittedAt ? t.submitted : t.pending}</span></div>
            {review.submittedAt && <><dl className="score-list">{dimensions.map(key => <div key={key}><dt>{t[key]}</dt><dd>{review[key]} / 5</dd></div>)}</dl>
              {review.notes && <p className="summary">{review.notes}</p>}</>}
          </li>)}</ul> : <p className="empty">{t.nobody}</p>}
        </section>}
      </div>
      <div className="detail-stack">
        {coordinator && !item.decision && <section className="card detail-card">
          <div className="mini-heading"><span className="activity-icon"><UserPlus size={18} aria-hidden /></span><h2>{t.assignment}</h2></div>
          {options.length ? <form className="form" onSubmit={assign}>
            <label htmlFor="reviewer">{t.pickReviewer}</label>
            <select id="reviewer" value={reviewer} onChange={e => setReviewer(e.currentTarget.value)} required>
              <option value="">{t.pickReviewer}</option>{options.map(option => <option value={option.id} key={option.id}>{option.name}</option>)}
            </select>
            <button className="button secondary" type="submit" disabled={busy || !reviewer}>{t.assignment}</button>
          </form> : <p className="hint">{t.allAssigned}</p>}
        </section>}
        {!coordinator && <section className="card detail-card">
          <div className="mini-heading"><span className="activity-icon"><ClipboardCheck size={18} aria-hidden /></span><h2>{t.myReview}</h2></div>
          <p className="hint">{readOnly ? t.readOnly : t.rubric}</p>
          <form className="form" onSubmit={event => { event.preventDefault(); saveReview(false) }}>
            {dimensions.map(key => <div key={key}>
              <label htmlFor={'score-' + key}>{t[key]}</label>
              <select id={'score-' + key} value={scores[key] ?? ''} disabled={readOnly || busy}
                onChange={event => setScores({ ...scores, [key]: event.currentTarget.value ? Number(event.currentTarget.value) : null })}>
                <option value="">{t.pickScore}</option>{[1, 2, 3, 4, 5].map(n => <option value={n} key={n}>{n}</option>)}
              </select>
            </div>)}
            <label htmlFor="review-notes">{t.notes}</label><textarea id="review-notes" rows={4} value={scores.notes} maxLength={2000} disabled={readOnly || busy}
              onChange={event => setScores({ ...scores, notes: event.currentTarget.value })} />
            {!readOnly && <div className="actions">
              <button className="button secondary" type="submit" disabled={busy}>{t.saveDraft}</button>
              <button className="button primary" type="button" disabled={busy || anyMissing} onClick={() => { setDialogError(undefined); setModal('submit') }}>{t.submit}</button>
            </div>}
            {mine?.submittedAt && <small className="hint">{t.submitted} · {formatDate(mine.submittedAt, locale)}</small>}
          </form>
        </section>}
        {(coordinator || item.decision) && <section className="card detail-card">
          <div className="mini-heading"><span className="activity-icon"><Check size={18} aria-hidden /></span><h2>{t.decision}</h2></div>
          {item.decision ? <><p className="hint">{t.closed}</p><p className="summary">{item.decisionNote}</p></>
            : <><p className="hint">{t.needsReviews}</p><button className="button primary" type="button" disabled={item.stage !== 'ready' || busy}
              onClick={() => { setNote(''); setDecision('approved'); setDialogError(undefined); setModal('decision') }}>{t.decide}</button></>}
        </section>}
        <section className="card detail-card">
          <h2>{coordinator ? t.audit : t.myActivity}</h2>
          <Activity locale={locale} t={t} events={detail.events.slice(0, 6)} />
        </section>
      </div>
    </div>
    {modal && <Dialog title={modal === 'decision' ? t.decide : t.submit} close={() => setModal(undefined)} t={t} busy={busy}>
      {!!dialogError && <p className="alert" role="alert">{message(dialogError, t)}</p>}
      {modal === 'decision' ? <form className="form" onSubmit={event => {
        event.preventDefault(); void command('/decision', 'POST', { decision, note }, 'decisionNotice', true)
      }}>
        <label htmlFor="decision">{t.outcome}</label>
        <select id="decision" value={decision} onChange={event => setDecision(event.currentTarget.value)}>
          <option value="approved">{t.stages.approved}</option><option value="declined">{t.stages.declined}</option>
        </select>
        <label htmlFor="rationale">{t.rationale}</label>
        <textarea id="rationale" value={note} onChange={event => setNote(event.currentTarget.value)} rows={4} minLength={3} maxLength={1500} required />
        <button className="button primary" type="submit" disabled={busy}>{t.decide}</button>
      </form> : <><p className="dialog-copy">{t.submitCopy}</p><div className="actions">
        <button className="button secondary" type="button" disabled={busy} onClick={() => setModal(undefined)}>{t.continue}</button>
        <button className="button primary" type="button" disabled={busy || anyMissing} onClick={() => saveReview(true)}>{t.submit}</button>
      </div></>}
    </Dialog>}
  </>
}
