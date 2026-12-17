import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClientProvider } from '@tanstack/react-query'
import { BrowserRouter } from 'react-router'
import App from './app/App'
import { createQueryClient } from './app/queryClient'
import { initColorMode } from './features/theme/mode'
import { onChunkLoadError } from './lib/build'
import './styles.css'

initColorMode()
// a lazily loaded file failed to load: after a deploy, load the new build
window.addEventListener('vite:preloadError', () => void onChunkLoadError())
const queryClient = createQueryClient()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <App />
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>,
)
