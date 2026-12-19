import { useId, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { activities, matchesActivity, type Activity, type ActivityFilters } from './library'
import { choreIdeas, matchesChore, type ChoreIdea } from './choreIdeas'
import { benefitLabels } from '../shared/labels'
import './ideas.css'

type Choices = {
  onChoose: (activity: Activity) => void
  onChore?: (idea: ChoreIdea) => void
}
const defaults: ActivityFilters = { minutes: 60, age: 0, place: 'any', energy: 'any', budget: 'free', query: '' }
const ages = Array.from({ length: 16 }, (_, i) => i + 3)

export function IdeaPicker({ onChoose, onChore, disabled }: Required<Choices> & { disabled?: boolean }) {
  const ref = useRef<HTMLDialogElement>(null)
  const [open, setOpen] = useState(false)
  const heading = useId()
  const label = 'Библиотека дел и занятий'
  return <>
    <button className="idea-trigger" type="button" aria-haspopup="dialog" disabled={disabled}
      onClick={() => { setOpen(true); ref.current?.showModal() }}>{label}</button>
    {createPortal(<dialog className="idea-dialog" ref={ref} aria-labelledby={heading} onClose={() => setOpen(false)}>
      <header><h2 id={heading}>{label}</h2><button type="button" onClick={() => ref.current?.close()}>Закрыть</button></header>
      {open && <ActivityLibrary
        onChoose={idea => { ref.current?.close(); onChoose(idea) }}
        onChore={idea => { ref.current?.close(); onChore(idea) }} />}
    </dialog>, document.body)}
  </>
}

export function ActivityLibrary({ onChoose, onChore }: Choices) {
  const [chores, setChores] = useState(!!onChore)
  const [filters, setFilters] = useState(defaults)
  const [benefit, setBenefit] = useState('')
  const patch = (fields: Partial<ActivityFilters>) => setFilters(f => ({ ...f, ...fields }))
  const closestAge = (a: {age: number}, b: {age: number}) => filters.age ? b.age - a.age : a.age - b.age
  const tasks = choreIdeas.filter(a => matchesChore(a, filters, benefit)).sort(closestAge)
  const games = activities.filter(a => matchesActivity(a, filters)).sort(closestAge)
  const count = chores ? tasks.length : games.length
  return <section className="ideas" aria-label="Подбор по возрасту">
    {onChore ? <div className="idea-switch" role="group" aria-label="Что ищем">
      <button type="button" aria-pressed={chores} onClick={() => setChores(true)}>Дела</button>
      <button type="button" aria-pressed={!chores} onClick={() => setChores(false)}>Занятия вместе</button>
    </div> : <h2>Чем займёмся сегодня?</h2>}
    <div className="idea-filters">
      <label>{chores ? 'Возраст ребёнка' : 'Возраст младшего'}
        <select value={filters.age} onChange={e => patch({ age: Number(e.target.value) })}>
          <option value="0">Любой</option>
          {ages.map(age => <option key={age} value={age}>{age} {age < 5 ? 'года' : 'лет'}</option>)}
        </select>
      </label>
      <label>Есть времени
        <select value={filters.minutes} onChange={e => patch({ minutes: Number(e.target.value) })}>
          {[5, 10, 15, 20, 30, 60].map(v => <option key={v} value={v}>До {v} мин</option>)}
        </select>
      </label>
      {chores && <label>Польза<select value={benefit} onChange={e => setBenefit(e.target.value)}>
        <option value="">Любая</option>
        {Object.entries(benefitLabels).map(([v, name]) => <option key={v} value={v}>{name}</option>)}
      </select></label>}
      <label className="idea-query">Поиск<input type="search" placeholder={chores ? 'Рюкзак' : 'Бумага'} value={filters.query} onChange={e => patch({ query: e.target.value })} /></label>
      {!chores && <>
        <label>Где<select value={filters.place} onChange={e => patch({ place: e.target.value })}><option value="any">Где угодно</option><option value="home">Дома</option><option value="outside">На улице</option></select></label>
        <label>Настроение<select value={filters.energy} onChange={e => patch({ energy: e.target.value })}><option value="any">Любое</option><option value="quiet">Спокойное</option><option value="active">Активное</option></select></label>
        <label>Бюджет<select value={filters.budget} onChange={e => patch({ budget: e.target.value })}><option value="free">Без покупок</option><option value="any">Любой</option></select></label>
      </>}
    </div>
    <div className="idea-results"><strong role="status">Подходит вариантов · {count}</strong>
      <button type="button" onClick={() => { setFilters(defaults); setBenefit('') }}>Сбросить фильтры</button></div>
    {!count ? <p>Совпадений нет. Попробуйте убрать слово из поиска или увеличить время.</p> :
      <p className="idea-hint">Возраст и время — ориентиры. {chores ? 'Выберите посильное дело. Перед назначением его можно изменить.' : 'Обсудите роли и измените план перед сохранением.'}</p>}
    <div className="idea-grid">
      {chores && onChore && tasks.map(a => <article key={a.title}>
        <div><span>{benefitLabels[a.benefitType]}</span><b>{a.age}+ · {a.minutes} мин</b></div>
        <h3>{a.title}</h3><p>{a.description}</p>
        <button type="button" aria-label={`Выбрать дело «${a.title}»`} onClick={() => onChore(a)}>Выбрать дело</button>
      </article>)}
      {!chores && games.map(a => <article key={a.id}>
        <div><span>{a.value}</span><b>{a.age}+ · {a.minutes} мин</b></div>
        <h3>{a.title}</h3><p>{a.materials}</p>
        <details><summary>Как играть и кому что делать</summary>
          <ol>{a.steps.map(step => <li key={step}>{step}</li>)}</ol>
          <p><strong>Младшим</strong> {a.younger}</p><p><strong>Старшим</strong> {a.older}</p><p>{a.question}</p>
        </details>
        <button type="button" aria-label={`Выбрать занятие «${a.title}»`} onClick={() => onChoose(a)}>Выбрать и распределить роли</button>
      </article>)}
    </div>
  </section>
}
