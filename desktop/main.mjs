import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { initializeHost } from './bootstrap.mjs'
await initializeHost(resolve(dirname(fileURLToPath(import.meta.url)),'../..'))
await import('./product-main.mjs')

