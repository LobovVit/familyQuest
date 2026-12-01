// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { RuntimeContext } from '../../application/runtime'
import type { Runtime } from '../../application/ports'
import { FamilySubscription } from './FamilySubscription'

afterEach(cleanup)
function setup(renameFamily = vi.fn().mockResolvedValue({name: 'Соколовы'})) {
 const runtime = {gateway: {subscription: vi.fn().mockResolvedValue({name:'Моя семья',activeChildren:0,childLimit:3,paid:false,access:false,accessUntil:'2026-10-29T10:00:00Z'}),renameFamily}} as unknown as Runtime
 render(<RuntimeContext.Provider value={runtime}><FamilySubscription /></RuntimeContext.Provider>)
 return renameFamily
}
it('lets a parent save the family name even without an active subscription', async () => {
 const renameFamily = setup()
 fireEvent.change(await screen.findByLabelText('Название семьи'), {target:{value:'  Соколовы  '}})
 fireEvent.click(screen.getByRole('button',{name:'Сохранить название'}))
 expect((await screen.findByRole('status')).textContent).toBe('Название семьи сохранено.')
 expect(renameFamily).toHaveBeenCalledWith('Соколовы')
 expect((screen.getByLabelText('Название семьи') as HTMLInputElement).value).toBe('Соколовы')
 expect((screen.getByRole('button',{name:'Сохранить название'}) as HTMLButtonElement).disabled).toBe(true)
})
it('retains unsaved text when saving fails and permits retry', async () => {
 const renameFamily = setup(vi.fn().mockRejectedValueOnce(new Error('Нет связи')).mockResolvedValueOnce({name:'Соколовы'}))
 fireEvent.change(await screen.findByLabelText('Название семьи'), {target:{value:'Соколовы'}})
 fireEvent.click(screen.getByRole('button',{name:'Сохранить название'}))
 expect((await screen.findByRole('alert')).textContent).toBe('Нет связи')
 expect((screen.getByLabelText('Название семьи') as HTMLInputElement).value).toBe('Соколовы')
 fireEvent.click(screen.getByRole('button',{name:'Сохранить название'}))
 await waitFor(()=>expect(renameFamily).toHaveBeenCalledTimes(2))
 await screen.findByRole('status')
})

it('preserves permanent access without inviting another payment', async () => {
 const runtime = {gateway: {subscription: vi.fn().mockResolvedValue({name:'Existing family',activeChildren:1,childLimit:3,accessUntil:null,paid:false,access:true})}} as unknown as Runtime
 render(<RuntimeContext.Provider value={runtime}><FamilySubscription /></RuntimeContext.Provider>)
 expect(await screen.findByText('Срок доступа не ограничен')).toBeTruthy()
 expect(screen.getByText(/Оформлять новую платную подписку не нужно/)).toBeTruthy()
 expect(screen.queryByRole('link')).toBeNull()
})
it('shows unlimited children and the central cabinet for managed access', async () => {
 const runtime = {gateway: {subscription: vi.fn().mockResolvedValue({name:'Managed family',activeChildren:8,childLimit:3,childrenUnlimited:true,billingManaged:true,accessUntil:'2026-12-01T00:00:00Z',paid:true,access:true})}} as unknown as Runtime
 render(<RuntimeContext.Provider value={runtime}><FamilySubscription /></RuntimeContext.Provider>)
 expect(await screen.findByText(/8 · без ограничения количества/)).toBeTruthy()
 expect(screen.getByRole('link',{name:/Управлять подпиской/}).getAttribute('href')).toBe('https://lovit.tech/billing')
})
