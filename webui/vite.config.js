import { fileURLToPath, URL } from 'node:url'

import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// Vite plays the proxy of the auth method "proxy": it sends this name as the signed-in user.
const devUser = process.env.DEV_USER

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [
    vue(),
  ],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url))
    }
  },
  optimizeDeps: {
    exclude: ['primevue/chart']
  },
  base: "/",
  server: {
    proxy: {
      '/api': { // This is the path you want to proxy
        target: 'http://127.0.0.1:8085',
        changeOrigin: true,
        headers: devUser ? { 'Remote-User': devUser } : {},
        secure: false, // if you are using an HTTPS API, set this to true
        // Configure how cookies and headers should be handled
        cookieDomainRewrite: {
          // Change the domain of the cookies to localhost
          '*': ''
        }
      }
    }
  }
})




