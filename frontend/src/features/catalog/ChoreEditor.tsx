import { useEffect, useRef } from 'react'
import { localDate } from '../../domain/date'
import type { Dispatch, SetStateAction } from 'react'
import type { BenefitType, ChoreDraft, Participant, Schedule, TimeWindow } from '../../domain/models'
import { participantAvatar } from '../../domain/avatar'
import { benefitLabels, scheduleLabels, windowLabels } from '../shared/labels'
export function ChoreEditor({
  draft,
  isNew,
  busy,
  onCancel,
  onSave,
  onToggleParticipant,
  participants,
  setDraft,
}: {
  draft: ChoreDraft
  isNew: boolean
  busy: boolean
  onCancel: () => void
  onSave: () => void
  onToggleParticipant: (participantId: number) => void
  participants: Participant[]
  setDraft: Dispatch<SetStateAction<ChoreDraft>>
}) {
  const title = useRef<HTMLInputElement>(null)
  useEffect(() => { if (isNew) title.current?.focus() }, [isNew])
  return (
    <fieldset className="chore-editor" disabled={busy}>
      <label>
        Название
        <input ref={title} maxLength={160} value={draft.title} onChange={(event) => setDraft({ ...draft, title: event.target.value })} />
      </label>
      <label>
        Описание
        <textarea value={draft.description} onChange={(event) => setDraft({ ...draft, description: event.target.value })} />
      </label>
      <div className="form-row">
        <label>
          Периодичность
          <select
            value={draft.schedule}
            onChange={(event) => {
              const schedule = event.target.value as Schedule
              setDraft({ ...draft, schedule, timeWindow: schedule === 'daily' ? draft.timeWindow : '',
                onceDate: isNew && schedule === 'once' ? localDate(new Date()) : undefined })
            }}
          >
            {Object.entries(scheduleLabels).map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </select>
        </label>
        {isNew && draft.schedule === 'once' ? <label>Дата
          <input type="date" min="2000-01-01" max="2100-12-31" required value={draft.onceDate ?? ''}
            onInput={e => setDraft({ ...draft, onceDate: e.currentTarget.value })} />
        </label> : <label>
          Когда
          <select
            disabled={draft.schedule !== 'daily'}
            value={draft.schedule === 'daily' ? draft.timeWindow : ''}
            onChange={(event) => setDraft({ ...draft, timeWindow: event.target.value as TimeWindow })}
          >
            {Object.entries(windowLabels).map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </select>
        </label>}
      </div>
      <label>
        Польза
        <select value={draft.benefitType} onChange={(event) => setDraft({ ...draft, benefitType: event.target.value as BenefitType })}>
          {Object.entries(benefitLabels).map(([value, label]) => (
            <option key={value} value={value}>
              {label}
            </option>
          ))}
        </select>
      </label>
      <label>
        Базовая ценность, ⭐
        <input min="1" type="number" value={draft.baseValue} onChange={(event) => setDraft({ ...draft, baseValue: Number(event.target.value) })} />
      </label>
      <p className="settings-note">Ориентир для ребёнка: простое дело — 15–20 ⭐, обычное — 25–35 ⭐, длительное или с несколькими шагами — 40–60 ⭐. После подтверждения начисляется базовая ценность × средняя оценка / 5. Помощь взрослого в совместном деле не повод снижать оценку.</p>
      <div className="participant-picker" aria-label="Участники обязанности">
        {participants.map((person) => (
          <label className={draft.participantIds.includes(person.id) ? 'active' : ''} key={person.id}>
            <input checked={draft.participantIds.includes(person.id)} onChange={() => onToggleParticipant(person.id)} type="checkbox" />
            <span>{participantAvatar(person)}</span>
            <strong>{person.name}</strong>
          </label>
        ))}
      </div>
      <div className="editor-actions">
        <button type="button" onClick={onCancel}>
          Отмена
        </button>
        <button type="button" disabled={isNew && draft.schedule === 'once' && (!draft.onceDate || draft.onceDate < '2000-01-01' || draft.onceDate > '2100-12-31')} onClick={onSave}>
          {busy ? 'Сохраняем…' : 'Сохранить'}
        </button>
      </div>
    </fieldset>
  )
}
