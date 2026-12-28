import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import App from './App'
import './index.css'

// Hiçbir kutunun almadığı dosya bırakılınca tarayıcı onu panelin yerine açardı; yazılmakta olanlar kaybolurdu.
for (const kind of ['dragover', 'drop'] as const) window.addEventListener(kind, event => { if (event.dataTransfer?.types.includes('Files')) event.preventDefault() })

createRoot(document.getElementById('root')!).render(<StrictMode><App /></StrictMode>)
