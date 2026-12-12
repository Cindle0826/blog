import { defineConfig, loadEnv } from 'vite'
import react from '@vitejs/plugin-react'

// 後台掛在 /admin，正式環境由 Firebase Hosting 跟公開站放在同一個網域。
//
// 本機開發時把 /api 與 /images 轉給 Go server（:8080）。瀏覽器看到的永遠
// 是同源，所以後端不需要處理 CORS——開發和正式環境的行為一致，也不會因為
// 某天忘了關掉 CORS 而在線上放寬瀏覽器的保護。
//
// 想連到別台後端（例如接 Firestore 模擬器的測試用 server），不用改這個檔：
//   ADMIN_API_TARGET=http://localhost:8091 ADMIN_PORT=5174 npm run dev
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, '.', 'ADMIN_')
  const target = env.ADMIN_API_TARGET || 'http://localhost:8080'
  return {
    base: '/admin/',
    plugins: [react()],
    server: {
      port: Number(env.ADMIN_PORT) || 5173,
      strictPort: true,
      proxy: {
        '/api': target,
        '/images': target,
      },
    },
    build: {
      outDir: 'dist',
      sourcemap: false,
    },
  }
})
