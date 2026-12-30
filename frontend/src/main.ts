import './app.css'
import { Window } from '@wailsio/runtime'
import { loadSettings } from './lib/settings'
import { setTheme } from './lib/theme.svelte'
import { mount } from 'svelte'
import App from './App.svelte'

// Apply the active theme to CSS variables and start syncing the native NSWindow
// background colour before mounting the first frame.
const bgReady = setTheme(loadSettings().theme)

mount(App, { target: document.getElementById('app')! })

void bgReady.finally(() => {
  requestAnimationFrame(() => {
    requestAnimationFrame(() => {
      void Window.Show()
        .catch(() => {})
        .finally(() => {
          ;(window as unknown as { __gitgummyWindowShown?: boolean }).__gitgummyWindowShown = true
          window.dispatchEvent(new Event('gitgummy:window-shown'))
        })
    })
  })
})
