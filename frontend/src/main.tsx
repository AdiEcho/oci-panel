import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import './styles.css'
import { App } from './App'
import { AuthProvider } from './store/auth'
import { configureApiAuth } from './lib/api'

configureApiAuth({
  onUnauthorized: () => {
    localStorage.removeItem('oci_user')
    window.location.href = '/login'
  }
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <BrowserRouter>
      <AuthProvider>
        <App />
      </AuthProvider>
    </BrowserRouter>
  </StrictMode>
)
