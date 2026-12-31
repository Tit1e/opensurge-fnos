// @vitest-environment jsdom
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { request } from '../api'
import { activateLanguage } from '../i18n'
import { CheckupPage } from './CheckupPage'
vi.mock('../api',()=>({request:vi.fn()}))
afterEach(()=>{cleanup();vi.resetAllMocks()})
it('keeps scheduled delivery and manual route diagnosis separate',async()=>{
  activateLanguage('zh-Hans')
  const scheduled=[{id:'tunnel',state:'disconnected',at:10,failures:3}]
  const manual=['baidu','bilibili','google','github'].map((id,i)=>({id,state:i<2?'ok':'timeout',at:12}))
  vi.mocked(request).mockResolvedValueOnce({scheduled,manual:null}).mockResolvedValueOnce({scheduled,manual})
  render(<CheckupPage/>)
  await screen.findByText('隧道无可用连接')
  expect(request).toHaveBeenCalledTimes(1)
  expect(request).toHaveBeenCalledWith('/api/v1/checkup',undefined)
  await userEvent.click(screen.getByText('一键体检'))
  await screen.findByText(/国内直连正常/)
  expect(request).toHaveBeenLastCalledWith('/api/v1/checkup/tests',{method:'POST',body:'{}'})
  expect(screen.getByText(/连续异常 × 3/)).toBeTruthy()
})
it('does not diagnose a proxy outage from a challenge or missing route',async()=>{
  activateLanguage('zh-Hans')
  vi.mocked(request).mockResolvedValue({scheduled:[],manual:[{id:'google',state:'unconfirmed',code:204,at:1},{id:'ai.claude',state:'challenge',code:403,at:1}]})
  render(<CheckupPage/>)
  await screen.findByText('站点验证')
  expect(screen.queryByText(/两个代理目标均失败|近期入口异常/)).toBeNull()
})
