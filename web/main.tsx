import '@/styles/main.scss';
import { createApp } from 'vue';
import I18NextVue from 'i18next-vue';
import App from '@/app';
import { i18n } from '@/lib/i18n';
import { createPanelRouter } from '@/router';

const router = createPanelRouter();
const app = createApp(App).use(router).use(I18NextVue, { i18next: i18n });
void router.isReady().then(() => app.mount('#app'));
