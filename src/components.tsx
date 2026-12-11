import { useEffect, useRef, type ReactNode } from 'react'
import { ArrowRight, Check, ClipboardCheck, FilePlus2, FolderOpen, UserPlus, X } from 'lucide-react'
import type { Copy } from './copy'
import { formatDate, recordTitle, RequestError, type AuditEvent, type EventKind, type Locale, type Stage } from './model'

export function message(error: unknown, t: Copy) {
  if (error instanceof RequestError && Object.hasOwn(t.errors, error.code)) {
    return t.errors[error.code as keyof Copy['errors']]
  }
  return t.errors.service
}

export function Tag({ stage, t }: { stage: Stage; t: Copy }) {
  return <span className={'tag ' + stage}><span />{t.stages[stage]}</span>
}

const activityIcons: Record<EventKind, typeof Check> = {
  application_created: FolderOpen, reviewer_assigned: UserPlus, review_submitted: ClipboardCheck,
  attachment_added: FilePlus2, decision_approved: Check, decision_declined: X,
}

export function Activity({ events, locale, t, open }: { events: AuditEvent[]; locale: Locale; t: Copy; open?: (id: string) => void }) {
  if (!events.length) return <p className="empty">{t.noActivity}</p>
  return <ul className="activity-list">{events.map(event => {
    const Icon = activityIcons[event.action]
    return <li key={event.id}>
      <span className="activity-icon"><Icon size={17} aria-hidden /></span>
      <div className="activity-text">
        <strong>{t.events[event.action]}</strong>
        {open ? <button type="button" className="text-link" onClick={() => open(event.applicationId)}>{recordTitle(event, locale)}</button>
          : <span>{recordTitle(event, locale)}</span>}
        <small>{event.actor} · <time dateTime={event.createdAt}>{formatDate(event.createdAt, locale)}</time></small>
      </div>
      {open && <ArrowRight className="activity-arrow" size={14} aria-hidden />}
    </li>
  })}</ul>
}

export function Dialog({ title, close, t, children, busy = false }: {
  title: string; close: () => void; t: Copy; children: ReactNode; busy?: boolean;
}) {
  const element = useRef<HTMLDialogElement>(null)
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    const dialog = element.current
    dialog?.showModal()
    heading.current?.focus()
    return () => { dialog?.close() }
  }, [])
  return <dialog className="dialog" ref={element} aria-labelledby="dialog-title" onCancel={event => {
    event.preventDefault()
    if (!busy) close()
  }}>
    <div className="dialog-inner">
      <div className="dialog-top">
        <h2 id="dialog-title" tabIndex={-1} ref={heading}>{title}</h2>
        <button className="icon-button" type="button" aria-label={t.close} disabled={busy} onClick={close}><X size={21} aria-hidden /></button>
      </div>
      {children}
    </div>
  </dialog>
}
