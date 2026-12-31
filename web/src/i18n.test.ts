import { fnosMessages } from './i18n.fnos'
import { setBrowserSession } from './lanAccess'
import { afterEach, describe, expect, it } from 'vitest'
import { activateLanguage, prepareLanguage, resolveLanguage, resolveSystemLanguage, t } from './i18n'

describe('interface language', () => {
  afterEach(() => activateLanguage('zh-Hans'))

  it('uses Chinese for any Chinese system preference and English otherwise', () => {
    expect(resolveSystemLanguage(['zh-Hant-HK', 'en-US'])).toBe('zh-Hans')
    expect(resolveSystemLanguage(['en-GB', 'zh-Hans'])).toBe('en')
    expect(resolveSystemLanguage(['ja-JP'])).toBe('en')
    expect(resolveLanguage('system')).toMatch(/^(zh-Hans|en)$/)
  })

  it('translates interface and SVG messages with interpolation', async () => {
    await prepareLanguage('en')
    activateLanguage('en')
    expect(t('网络与 DHCP 接管')).toBe('Network & DHCP Takeover')
    expect(t('已关闭 {{count}} 个连接，等待客户端建立新连接。', { count: 3 })).toBe('Closed 3 connections; waiting for clients to establish new ones.')
    expect(t('主路由关闭 DHCP，OpenSurge 为现有局域网中的设备提供 DHCP、DNS 和默认网关。')).toContain('default gateway')
  })
})

it('keeps NAS copy separate from client names and Mac UI in both languages', async () => {
  setBrowserSession({ mode: 'lan', fnos: true })
  try {
    await prepareLanguage('en')
    for (const language of ['zh-Hans', 'en'] as const) {
      activateLanguage(language)
      for (const [key, messages] of fnosMessages) {
        const text = t(key)
        expect(text).toBe(messages[language === 'en' ? 1 : 0])
        expect(text).not.toMatch(/Mac|macOS|\bPF\b/)
        expect(text.match(/{{\w+}}/g)?.sort()).toEqual(key.match(/{{\w+}}/g)?.sort())
      }
      expect(t('Mac')).toBe('Mac')
      expect(t('可在 Mac 全局出口和设备出口中选择 {{name}}', { name: 'Mac Studio' })).toContain('Mac Studio')
      expect(t('已观察到邻居 MAC {{mac}}，等待该 IPv4 经过 Mac', { mac: '00:11' })).toContain('MAC 00:11')
    }
  } finally {
    setBrowserSession({ mode: 'local' })
    activateLanguage('zh-Hans')
  }
  expect(t('本机 Mac')).toBe('本机 Mac')
})
