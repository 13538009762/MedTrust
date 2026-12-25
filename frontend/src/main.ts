import { createApp } from 'vue'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import 'element-plus/dist/index.css'
import * as ElementPlusIconsVue from '@element-plus/icons-vue'
import zhCn from 'element-plus/es/locale/lang/zh-cn'

import App from './App.vue'
import router from './router'
import { initApiClient } from './bootstrap/configureApiClient'
import { registerEncounterDraftCleanup } from './utils/encounterDraftStorage'
import './styles/tokens.css'
import './styles/utilities.css'
import './assets/theme.css'
import './styles/clinical-workstation.css'

const app = createApp(App)
app.use(createPinia())
app.use(router)
initApiClient()
registerEncounterDraftCleanup()
app.use(ElementPlus, { locale: zhCn })

for (const [key, component] of Object.entries(ElementPlusIconsVue)) {
  app.component(key, component)
}

app.mount('#app')
