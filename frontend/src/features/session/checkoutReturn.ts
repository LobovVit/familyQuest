import { loginNavigation } from './loginNavigation'

const key = 'familyquest:checkout-return'
const destination = 'https://lovit.tech/checkout/familyquest'
const ttl = 30 * 60 * 1000

// The link starts one tab-local continuation. It supplies no account or URL.
export function isCheckoutEntry(search: string) {
 const values = new URLSearchParams(search).getAll('checkout')
 return values.length === 1 && values[0] === '1'
}

export function rememberCheckoutEntry() {
 if (!isCheckoutEntry(window.location.search)) return
 try { window.sessionStorage.setItem(key, String(Date.now())) } catch { /* Continue without automatic navigation. */ }
}

export function returnToCheckout() {
 try {
  const started = Number(window.sessionStorage.getItem(key))
  const elapsed = Date.now() - started
  window.sessionStorage.removeItem(key)
  if (started <= 0 || !Number.isFinite(elapsed) || elapsed < 0 || elapsed > ttl) return false
 } catch { return false }
 loginNavigation.open(destination)
 return true
}
