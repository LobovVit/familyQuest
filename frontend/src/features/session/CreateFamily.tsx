import { useRef, useState } from 'react'
import { useRuntime } from '../../application/runtime'
import type { Participant } from '../../domain/models'

export function CreateFamily({ onCreated }: { onCreated: (profiles: Participant[], pin: string) => Promise<void> }) {
 const { gateway } = useRuntime()
 const submitting = useRef(false)
 const [busy, setBusy] = useState(false)
 const [error, setError] = useState('')
 return <form className="stack-form" onSubmit={async event => {
  event.preventDefault()
  if (submitting.current) return
  const form = event.currentTarget
  const values = new FormData(form)
  const pin = String(values.get('pin') ?? '')
  setError('')
  if (!/^\d{6}$/.test(pin)) { setError('Введите PIN из 6 цифр.'); return }
  if (pin !== values.get('confirmPin')) { setError('PIN-коды не совпадают. Повторите ввод.'); return }
  submitting.current = true
  setBusy(true)
  try {
   const profiles = await gateway.registerFamily({ name: 'Моя семья', parentName: 'Мама', pin })
   await onCreated(profiles, pin)
  }
  catch (error) { setError(error instanceof Error ? error.message : 'Не удалось создать семью. Повторите попытку.') }
  finally { submitting.current = false; setBusy(false) }
 }}>
  <h2>Подключите «Семейные дела»</h2>
  <p>Задайте PIN родителя. Мы создадим «Мою семью» с профилями «Мама» и «Ребёнок». Названия и PIN ребёнка можно настроить позже.</p>
  <label>PIN родителя<input name="pin" type="password" inputMode="numeric" autoComplete="new-password" pattern="[0-9]{6}" minLength={6} maxLength={6} required disabled={busy} aria-describedby="family-pin-help" /></label>
  <label>Повторите PIN<input name="confirmPin" type="password" inputMode="numeric" autoComplete="new-password" pattern="[0-9]{6}" minLength={6} maxLength={6} required disabled={busy} /></label>
  <p id="family-pin-help">6 цифр для входа в ваш семейный профиль. Не сообщайте PIN детям.</p>
  <p>Создание семьи не активирует подписку. Для добавления детей и новых дел потребуется действующий доступ к сервису.</p>
  {error && <p role="alert">{error}</p>}
  <button disabled={busy} type="submit">{busy ? 'Подключаем…' : 'Подключить семейные дела'}</button>
  <button type="button" disabled={busy} onClick={() => void gateway.logout()}>Выйти из аккаунта</button>
 </form>
}
