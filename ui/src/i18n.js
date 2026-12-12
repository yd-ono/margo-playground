// Minimal i18n: Japanese is the default language; English is available from
// the masthead. Strings are written inline as tr('日本語', 'English').
const KEY = 'margo.lang';
export let lang = localStorage.getItem(KEY) || 'ja';
document.documentElement.lang = lang;

export function tr(ja, en) { return lang === 'en' && en !== undefined ? en : ja; }

export function setLang(l) {
  lang = l;
  localStorage.setItem(KEY, l);
  document.documentElement.lang = l;
}

export const locale = () => (lang === 'en' ? 'en-US' : 'ja-JP');
