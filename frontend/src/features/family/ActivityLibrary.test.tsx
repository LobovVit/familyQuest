// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { Runtime } from '../../application/ports'
import { RuntimeContext } from '../../application/runtime'
import { localDate } from '../../domain/date'
import { FirstFamilyTask } from '../today/FirstFamilyTask'
import { ActivityLibrary } from './ActivityLibrary'
import { choreIdeas, matchesChore } from './choreIdeas'
import { activities, matchesActivity } from './library'

beforeEach(() => {
  // jsdom has no native dialog lifecycle.
  HTMLDialogElement.prototype.showModal = function () { this.open = true }
  HTMLDialogElement.prototype.close = function () { this.open = false; this.dispatchEvent(new Event('close')) }
})
afterEach(cleanup)

const choose = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } })
const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))

it('respects the lower bound for each idea and has short, free choices at every age', () => {
  const criteria = { minutes: 60, age: 0, place: 'any', energy: 'any', budget: 'any', query: '' }
  for (const idea of choreIdeas) {
    expect(matchesChore(idea, { ...criteria, age: idea.age - 1 }, '')).toBe(false)
    expect(matchesChore(idea, { ...criteria, age: idea.age }, idea.benefitType)).toBe(true)
  }
  for (const age of Array.from({ length: 16 }, (_, i) => i + 3)) {
    const filters = { ...criteria, age, minutes: 5, budget: 'free' }
    expect(activities.some(a => matchesActivity(a, filters))).toBe(true)
    expect(choreIdeas.some(a => matchesChore(a, filters, ''))).toBe(true)
  }
})

it('shares time and age between sections while keeping category-specific filters separate', () => {
  const onChore = vi.fn(), onChoose = vi.fn()
  render(<ActivityLibrary onChore={onChore} onChoose={onChoose} />)
  choose('Возраст ребёнка', '6')
  choose('Есть времени', '10')
  choose('Польза', 'self')
  expect(screen.getByText('Собрать рюкзак')).toBeTruthy()
  expect(screen.queryByText('Спланировать неделю')).toBeNull()
  click('Занятия вместе')
  expect((screen.getByLabelText('Возраст младшего') as HTMLSelectElement).value).toBe('6')
  expect(screen.queryByText('Театр теней')).toBeNull()
  expect(screen.queryByText('Карта звуков')).toBeNull()
  choose('Поиск', '  ОрКеСтР ')
  click('Выбрать занятие «Семейный оркестр»')
  expect(onChoose).toHaveBeenCalledWith(expect.objectContaining({ id: 'rhythm' }))
  click('Дела')
  expect(screen.getByText(/Совпадений нет/)).toBeTruthy()
  click('Сбросить фильтры')
  expect(screen.getByText('Спланировать неделю')).toBeTruthy()
  expect(onChore).not.toHaveBeenCalled()
})

function first(access = true) {
  const onAssign = vi.fn()
  const runtime = { gateway: { subscription: vi.fn().mockResolvedValue({ access }) } } as unknown as Runtime
  const children = ['Саша','Кира'].map((name, i) => ({ id: i + 2, name, role: 'child' as const, active: true }))
  render(<RuntimeContext.Provider value={runtime}><FirstFamilyTask childrenProfiles={children} assignments={[]} ready visible
    onAddChild={vi.fn()} onAssign={onAssign} onOpenProfile={vi.fn()} onSettings={vi.fn()} onActivity={vi.fn()} showTelegram />
  </RuntimeContext.Provider>)
  return onAssign
}

it('keeps the first task editable through a failed assignment and suggests Telegram only after success', async () => {
  const onAssign = first().mockRejectedValueOnce(new Error('Попробуйте ещё раз'))
  const title = await screen.findByLabelText('Название дела') as HTMLInputElement
  choose('Кому', '3')
  click('Библиотека дел и занятий')
  click('Выбрать дело «Найти пары носков»')
  expect(title.value).toBe('Найти пары носков')
  choose('Название дела', 'Мои носки')
  choose('Подсказка ребёнку', 'Сложи в корзину')
  expect(onAssign).not.toHaveBeenCalled()
  click('Назначить дело')
  expect(await screen.findByRole('alert')).toBeTruthy()
  expect(title.value).toBe('Мои носки')
  expect(screen.queryByRole('link')).toBeNull()
  click('Назначить дело')
  expect(await screen.findByText('Дело назначено')).toBeTruthy()
  expect(onAssign).toHaveBeenLastCalledWith({
    title: 'Мои носки', description: 'Сложи в корзину', benefitType: 'family', participantIds: [3],
    onceDate: localDate(new Date()), schedule: 'once', baseValue: 20, timeWindow: '', executionMode: 'assigned',
  })
  expect(screen.getByRole('link').getAttribute('href')).toBe('https://lovit.tech/telegram?product=familyquest')
})
it('can cancel and write a custom task without losing it to another template', async () => {
  const save = first()
  await screen.findByLabelText('Название дела')
  click('Библиотека дел и занятий')
  click('Закрыть')
  choose('Название дела', 'Своё дело')
  expect(screen.queryByRole('button', { name: /Библиотека/ })).toBeNull()
  expect(save).not.toHaveBeenCalled()
  click('Назначить дело')
  await waitFor(() => expect(save).toHaveBeenCalledWith(expect.objectContaining({ title: 'Своё дело', description: '', benefitType: 'self' })))
})
it('keeps first assignment behind the family access check', async () => {
  first(false)
  expect(await screen.findByText(/нужен действующий доступ/)).toBeTruthy()
  expect(screen.queryByText('Библиотека дел и занятий')).toBeNull()
})
