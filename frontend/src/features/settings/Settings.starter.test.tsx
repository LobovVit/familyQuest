// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { ComponentProps } from 'react'
import { Settings } from './Settings'

afterEach(cleanup)

it('renames the starter child in place and shows that a separate PIN must be set', async () => {
 const onRename=vi.fn().mockResolvedValue(undefined)
 const dummy=vi.fn()
 const props={
  participants: [{ id:2, name:'Ребёнок', role:'child', active:true, needsPin:true }],
  tasks:[], rewards:[], pinEdit:null, newParticipant:{name:'',role:'child',pin:''}, newReward:{title:"",description:"",period:"week",rewardType:"free",starCost:0,smileCost:0,participantIds:[]},
  setPinEdit:dummy,setNewParticipant:dummy,setNewReward:dummy,backupBusy:false,
  onSavePin:dummy,onRename,onDeleteParticipant:dummy,onCreateParticipant:dummy,onExport:dummy,onImport:dummy,onDeleteReward:dummy,onCreateReward:dummy,onToggleRewardParticipant:dummy,
 } as unknown as ComponentProps<typeof Settings>
 render(<Settings {...props} />)
 expect(screen.getByText('Не задан')).toBeTruthy()
 expect(screen.getByRole('button',{name:'Задать PIN'})).toBeTruthy()
 fireEvent.click(screen.getByRole('button',{name:'Изменить имя'}))
 fireEvent.change(screen.getByLabelText('Имя профиля'),{target:{value:' Маша '}})
 fireEvent.click(screen.getByRole('button',{name:'Сохранить имя'}))
 await waitFor(()=>expect(onRename).toHaveBeenCalledExactlyOnceWith(2,'Маша'))
 expect(dummy).not.toHaveBeenCalled()
})
