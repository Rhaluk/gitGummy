import './app.css'
import { loadSettings } from './lib/settings'
import { setTheme } from './lib/theme.svelte'
import { mount } from 'svelte'
import App from './App.svelte'

// Before mounting, so the first frame already has the right colours.
setTheme(loadSettings().theme)

mount(App, { target: document.getElementById('app')! })
