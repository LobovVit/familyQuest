// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { RuntimeContext } from '../../application/runtime'
import type { Runtime } from '../../application/ports'
import { AccountLogin } from './AccountLogin'
import { loginNavigation } from './loginNavigation'

afterEach(() => { cleanup(); vi.restoreAllMocks(); window.history.replaceState(null, '', '/') })
const parent = { id: 1, name: 'Мама', role: 'parent', active: true }
const child = { id: 2, name: 'Ребёнок', role: 'child', active: true, needsPin: true }
const token = { participant: parent }
const connect = () => screen.getByRole('button', { name: 'Подключить семейные дела' })
function setup(
 registerFamily = vi.fn().mockResolvedValue([parent,child]),
 selectAccountProfile = vi.fn().mockResolvedValue(token),
 restored: unknown = { onboarding: true },
) {
 const open = vi.spyOn(loginNavigation, 'open').mockImplementation(() => {})
 const setSession = vi.fn()
 const runtime = {
  gateway: { restoreAccount: vi.fn().mockResolvedValue(restored), registerFamily, selectAccountProfile },
  session: { subscribe: () => () => {}, getParticipant: () => null, saveSession: setSession },
 } as unknown as Runtime
 render(<RuntimeContext.Provider value={runtime}><AccountLogin sso loginUrl="https://lovit.tech/login?product=familyquest" /></RuntimeContext.Provider>)
 return { registerFamily, selectAccountProfile, setSession, open }
}

async function fill(confirm = '739281') {
 fireEvent.change(await screen.findByLabelText('PIN родителя'), { target: { value: '739281' } })
 fireEvent.change(screen.getByLabelText('Повторите PIN'), { target: { value: confirm } })
}

it('creates the default family on explicit connect and opens the only parent with the same PIN', async () => {
 const { registerFamily, selectAccountProfile, setSession, open } = setup()
 await fill()
 expect(open).not.toHaveBeenCalled()
 expect(registerFamily).not.toHaveBeenCalled()
 expect(screen.queryByLabelText('Название семьи')).toBeNull()
 expect(screen.queryByLabelText('Ваше имя')).toBeNull()
 fireEvent.click(connect())
 await waitFor(() => expect(setSession).toHaveBeenCalledWith(token))
 expect(registerFamily).toHaveBeenCalledWith({ name: 'Моя семья', parentName: 'Мама', pin: '739281' })
 expect(selectAccountProfile).toHaveBeenCalledExactlyOnceWith(1, '739281')
})
it('rejects mismatched PIN confirmation before submitting', async () => {
 const { registerFamily } = setup()
 await fill('739282')
 fireEvent.click(connect())
 expect((await screen.findByRole('alert')).textContent).toContain('не совпадают')
 expect(registerFamily).not.toHaveBeenCalled()
})
it('permits a retry when creation fails', async () => {
 const registerFamily = vi.fn().mockRejectedValueOnce(new Error('Попробуйте ещё раз')).mockResolvedValueOnce([parent])
 const { setSession } = setup(registerFamily)
 await fill()
 fireEvent.click(connect())
 expect((await screen.findByRole('alert')).textContent).toBe('Попробуйте ещё раз')
 fireEvent.click(connect())
 await waitFor(() => expect(setSession).toHaveBeenCalledTimes(1))
 expect(registerFamily).toHaveBeenCalledTimes(2)
})
it('blocks duplicate submits while the request is pending', async () => {
 let done!: (profiles: unknown[]) => void
 const registerFamily = vi.fn().mockReturnValue(new Promise(resolve => { done = resolve }))
 const { setSession } = setup(registerFamily)
 await fill()
 const form = connect().closest('form')!
 fireEvent.submit(form); fireEvent.submit(form)
 expect(registerFamily).toHaveBeenCalledTimes(1)
 expect((screen.getByRole('button', { name: 'Подключаем…' }) as HTMLButtonElement).disabled).toBe(true)
 done([parent])
 await waitFor(() => expect(setSession).toHaveBeenCalledTimes(1))
})
it('allows manual PIN input after a failed automatic login without creating twice', async () => {
 const selectAccountProfile = vi.fn().mockRejectedValueOnce(new Error('Unavailable')).mockResolvedValueOnce(token)
 const { registerFamily, setSession } = setup(undefined, selectAccountProfile)
 await fill()
 fireEvent.click(connect())
 const pin = await screen.findByLabelText('PIN профиля') as HTMLInputElement
 expect(pin.value).toBe('')
 expect(screen.getByRole('status').textContent).toContain('Семья создана')
 fireEvent.change(pin, { target: { value: '739281' } })
 fireEvent.click(screen.getByRole('button',{name:'Открыть профиль'}))
 await waitFor(() => expect(setSession).toHaveBeenCalledTimes(1))
 expect(registerFamily).toHaveBeenCalledTimes(1)
})
it('does not choose a profile after recovering a concurrently created family with multiple adults', async () => {
 const { selectAccountProfile } = setup(vi.fn().mockResolvedValue([parent,child,{id:3,name:'Папа',role:'parent',active:true}]))
 await fill()
 fireEvent.click(connect())
 const choice = await screen.findByLabelText('Семейный профиль') as HTMLSelectElement
 expect(choice.value).toBe('')
 expect(selectAccountProfile).not.toHaveBeenCalled()
})
it('does not provision an existing family on login', async () => {
 const { registerFamily, selectAccountProfile } = setup(undefined,undefined,[parent])
 await screen.findByLabelText('Семейный профиль')
 expect(screen.queryByLabelText('PIN родителя')).toBeNull()
 expect(registerFamily).not.toHaveBeenCalled()
 expect(selectAccountProfile).not.toHaveBeenCalled()
})
