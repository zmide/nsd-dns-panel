import i18next from 'i18next';
import { ref } from 'vue';

const savedLang = (() => {
	try {
		return localStorage.getItem('nsd.lang') || (navigator.language.startsWith('zh') ? 'zh' : 'en');
	} catch {
		return 'zh';
	}
})();

export const language = ref<'zh' | 'en'>(savedLang === 'en' ? 'en' : 'zh');

void i18next.init({
	lng: language.value,
	fallbackLng: 'zh',
	resources: { zh: { translation: {} }, en: { translation: {} } },
});

export function setLanguage(next: 'zh' | 'en') {
	language.value = next;
	void i18next.changeLanguage(next);
	try {
		localStorage.setItem('nsd.lang', next);
	} catch {}
}

export function t(zh: string, en: string): string {
	return language.value === 'en' ? en : zh;
}

export const i18n = i18next;
