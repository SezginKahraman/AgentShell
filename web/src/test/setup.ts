import '@testing-library/jest-dom/vitest'
import { afterEach } from 'vitest'
import { forgetAll } from '../places'

// Tahta süzgeci adrese ve sessionStorage'a yazılır; testler birbirinin sorgusunu devralmasın.
afterEach(() => {
  window.history.replaceState(null, '', '/')
  window.sessionStorage.clear()
  forgetAll()
})
