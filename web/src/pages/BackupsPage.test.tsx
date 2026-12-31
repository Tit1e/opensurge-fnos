// @vitest-environment jsdom
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { request } from '../api'
import { activateLanguage } from '../i18n'
import { BackupsPage } from './BackupsPage'
import { Quality } from './AIQuality'
vi.mock('../api',()=>({request:vi.fn()}))
afterEach(()=>{cleanup();vi.restoreAllMocks();vi.resetAllMocks()})
it('blocks damaged copies and restores only the confirmed revision',async()=>{
  activateLanguage('zh-Hans')
  const user=userEvent.setup()
  vi.mocked(request).mockResolvedValue({revision:'current',keep:20,copies:[{id:'bad',valid:false,size:50,at:1},{id:'old',valid:true,size:80,at:2}]})
  render(<BackupsPage />)
  const buttons=await screen.findAllByText('恢复此版本')
  expect((buttons[0] as HTMLButtonElement).disabled).toBe(true)
  vi.spyOn(window,'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
  await user.click(buttons[1]);expect(request).toHaveBeenCalledTimes(1)
  await user.click(buttons[1]);expect(request).toHaveBeenCalledWith('/api/v1/backups',{method:'POST',headers:{'If-Match':'"current"'},body:'{"id":"old"}'})
})
it('sends only a candidate id to the independent probe',async()=>{
  activateLanguage('zh-Hans');const user=userEvent.setup()
  vi.mocked(request).mockResolvedValue({node:'B',provider:'test',result:{code:200,ms:345}})
  render(<Quality group="GPT" ranks={['A','B','foreign'].map(id=>({id,name:id,provider:'test',score:80,count:5,ok:5,delay:90,jitter:5,rate:1,until:0,samples:0,first:0,failures:0}))} current="A" members={['A','B']} targets={[{id:'chatgpt',host:'chatgpt.com'}]} until={0} busy={false}/>)
  expect(request).not.toHaveBeenCalled();await user.click(screen.getByText(/同地区节点评分/));await user.click(screen.getByText('测试备用'))
  expect(request).toHaveBeenCalledWith('/api/v1/ai-health/probe',{method:'POST',body:'{"group":"GPT","id":"chatgpt","probe":"B"}'})
  expect(await screen.findByText(/345 ms/)).toBeTruthy()
})
