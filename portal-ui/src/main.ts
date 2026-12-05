import './app.css';

import { locale } from '@prusa/connect-ui/i18n';
import { mount } from 'svelte';

import App from './App.svelte';

// The library's own words (the drop zone, dialogs) in the reader's language.
locale.set(navigator.languages?.[0] ?? navigator.language ?? 'en');

// Light or dark as the device is set, following it when it changes.
const dark = window.matchMedia('(prefers-color-scheme: dark)');
const follow = () => document.documentElement.classList.toggle('dark', dark.matches);
follow();
dark.addEventListener('change', follow);

mount(App, { target: document.getElementById('app')! });
