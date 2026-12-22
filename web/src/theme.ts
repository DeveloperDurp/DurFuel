const STORAGE_KEY = "fueltracker-theme"

const applyStoredTheme = (): void => {
  try {
    const stored = window.localStorage.getItem(STORAGE_KEY)
    if (stored === "light" || stored === "dark") {
      document.documentElement.dataset["theme"] = stored
      return
    }
  } catch {
    // Ignore restricted storage environments and fall back to system preference.
  }
  delete document.documentElement.dataset["theme"]
}

applyStoredTheme()
