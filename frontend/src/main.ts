import './assets/main.css'

import { createApp } from 'vue'
import { createPinia } from 'pinia'

import { configureHttpClient } from './api/http'
import App from './App.vue'
import router from './router'
import { useAuthStore } from './stores/auth'

const app = createApp(App)
const pinia = createPinia()

app.use(pinia)
app.use(router)

const authStore = useAuthStore(pinia)

// Wire HTTP client hooks after Pinia and Router exist so 401 responses clear state
// and redirect to /login with a clear session-expired notice.
configureHttpClient({
  getToken: () => authStore.token,
  onUnauthorized: () => {
    authStore.logout('Your session expired. Please sign in again.')
    if (router.currentRoute.value.path !== '/login') {
      void router.push('/login')
    }
  },
})

app.mount('#app')
