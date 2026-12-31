import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { activateLanguage, initialRequestedLanguage, prepareLanguage } from './i18n'

async function start() {
  const language = initialRequestedLanguage()
  await prepareLanguage(language)
  activateLanguage(language)
  const { BrowserApp } = await import('./BrowserApp')
  await import('./fusion.css')
  await import('./mobile-console.css')
  createRoot(document.getElementById('root')!).render(<StrictMode><BrowserApp /></StrictMode>)
}

void start().catch(() => {
  const error = document.getElementById('startup-error')
  if (error) error.hidden = false
})
