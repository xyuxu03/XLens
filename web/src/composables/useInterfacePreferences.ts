import { ref } from 'vue';
import { localStg } from '@/utils/storage';

const storageKey = `xlens.background.${localStg.get('lastLoginUserId') || 'default'}`;
const background = ref(localStorage.getItem(storageKey) || '');

export function useInterfacePreferences() {
  function setBackground(value: string) {
    background.value = value;
    if (value) localStorage.setItem(storageKey, value);
    else localStorage.removeItem(storageKey);
  }
  return { background, setBackground };
}
