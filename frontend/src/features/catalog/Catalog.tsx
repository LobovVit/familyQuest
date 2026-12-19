import type { Chore } from '../../domain/models'
import { avatarForRole } from '../../domain/avatar'
import { benefitLabels, scheduleLabels, windowLabels } from '../shared/labels'

type Props = {
  chores: Chore[]
  editingId: number | 'new' | null
  library: React.ReactNode
  editor: React.ReactNode
  onAdd: () => void
  onEdit: (chore: Chore) => void
}

export function Catalog({ chores, editingId, library, editor, onAdd, onEdit }: Props) {
  return <section className="catalog single"><div className="panel">
    <div className="section-heading compact">
      <h2>Справочник обязанностей</h2>
      {editingId === null && <div className="family-row">{library}<button type="button" onClick={onAdd}>Добавить</button></div>}
    </div>
    <div className="chore-grid">
      {editingId === 'new' && <article className="chore-card editing">{editor}</article>}
      {chores.map(chore => <article className={`chore-card ${editingId === chore.id ? 'editing' : ''}`} key={chore.id}>
        {editingId === chore.id ? editor : <>
          <div className="chore-card-head">
            <h3>{chore.title}</h3>
            <button disabled={editingId !== null} aria-label={`Редактировать ${chore.title}`} className="icon-button" onClick={() => onEdit(chore)} type="button">✏</button>
          </div>
          <p>{chore.description}</p>
          <div className="tag-row"><span>{benefitLabels[chore.benefitType]}</span></div>
          <div className="assignee-row">{chore.participantNames?.length
            ? chore.participantNames.map(name => <span key={name}>{avatarForRole()} {name}</span>)
            : <span>Не привязано</span>}</div>
          <footer><span>{scheduleLabels[chore.schedule]} · {windowLabels[chore.timeWindow]}</span><strong>{chore.baseValue} ⭐</strong></footer>
        </>}
      </article>)}
    </div>
  </div></section>
}
