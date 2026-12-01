import { computed, ref, watch } from 'vue'

// 主题偏好：white / black / system。
// 放在 localStorage 里，登录页与后台共用；"system" 跟随浏览器/系统深浅色。
const THEME_KEY = 'theme'
const media = window.matchMedia?.('(prefers-color-scheme: dark)') || null

function readTheme() {
  const saved = localStorage.getItem(THEME_KEY)
  return ['light', 'dark', 'system'].includes(saved) ? saved : 'system'
}

const theme = ref(readTheme())
const systemDark = ref(media?.matches ?? false)

function resolveTheme(value) {
  if (value === 'dark') return 'dark'
  if (value === 'light') return 'light'
  return systemDark.value ? 'dark' : 'light'
}

function applyTheme(value) {
  const resolved = resolveTheme(value)
  const root = document.documentElement
  root.classList.toggle('dark', resolved === 'dark')
  root.dataset.theme = resolved
  root.style.colorScheme = resolved
}

function setTheme(value) {
  if (!['light', 'dark', 'system'].includes(value)) return
  theme.value = value
  localStorage.setItem(THEME_KEY, value)
}

watch(theme, applyTheme, { immediate: true })
watch(systemDark, () => applyTheme(theme.value))
media?.addEventListener('change', e => { systemDark.value = e.matches })

const resolvedTheme = computed(() => resolveTheme(theme.value))

export function useTheme() {
  return {
    theme,
    resolvedTheme,
    setTheme,
  }
}
