import { AboutVersion } from '../features/about/AboutVersion'
import { useEffect, useState } from 'react'
import { FamilyQuestWorkspace } from '../features/FamilyQuestWorkspace'
import { AccountLogin } from '../features/session/AccountLogin'
import { isCheckoutEntry } from '../features/session/checkoutReturn'
import { useRuntime } from '../application/runtime'
import { useSession } from '../application/useSession'
export function FamilyQuestPage() {
 const { gateway } = useRuntime(), { participant } = useSession()
 const [config, setConfig] = useState<{saas:boolean;sso?:boolean;loginUrl?:string} | null>(null), [error,setError] = useState(''), [attempt,setAttempt] = useState(0)
 useEffect(() => {let active=true;setError('');void gateway.config().then(v=>{if(active)setConfig(v)}).catch(()=>{if(active)setError('Не удалось подключиться к сервису')});return()=>{active=false}},[gateway,attempt])
 useEffect(()=>{if(!config?.sso||!participant)return;const check=()=>{void gateway.participants().catch(()=>{})};window.addEventListener("focus",check);return()=>window.removeEventListener("focus",check)},[config?.sso,participant,gateway])
 if (!config) return <main className="account-entry"><p role="status">{error || 'Подключаемся…'}</p>{error && <button onClick={()=>setAttempt(v=>v+1)}>Повторить</button>}</main>
 if (config.saas && (!participant || (config.sso && (new URLSearchParams(window.location.search).get('sso') === 'complete' || isCheckoutEntry(window.location.search))))) return <><AccountLogin sso={config.sso} loginUrl={config.loginUrl} /><AboutVersion /></>
 return <><FamilyQuestWorkspace saas={config.saas} sso={config.sso} key={`${participant?.familyId ?? 0}:${participant?.id ?? 0}`} /><AboutVersion /></>
}
