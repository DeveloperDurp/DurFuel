/* Fueltracker showcase interactions. Vanilla, no dependencies, loaded with
   `defer`. The page remains fully readable without this file; every behavior
   here is enhancement. */
;(() => {
  /* ---------- dialog ---------- */
  const opener = document.querySelector("[data-dialog-open]")
  const dialog = opener ? document.getElementById(opener.dataset.dialogOpen) : null
  if (dialog) {
    opener.addEventListener("click", () => dialog.showModal())
    for (const btn of dialog.querySelectorAll("[data-dialog-close]"))
      btn.addEventListener("click", () => dialog.close())
    dialog.addEventListener("click", (e) => {
      if (e.target === dialog) dialog.close() /* backdrop */
    })
  }

  /* ---------- tabs (roving tabindex) ---------- */
  const tablist = document.querySelector('[role="tablist"]')
  if (tablist) {
    const tabs = [...tablist.querySelectorAll('[role="tab"]')].filter((t) => !t.disabled)
    const select = (tab, focus) => {
      for (const t of tabs) {
        const on = t === tab
        t.setAttribute("aria-selected", String(on))
        t.tabIndex = on ? 0 : -1
        const panel = document.getElementById(t.getAttribute("aria-controls"))
        if (panel) panel.hidden = !on
      }
      if (focus) tab.focus()
    }
    for (const tab of tabs) {
      tab.addEventListener("click", () => select(tab, false))
      tab.addEventListener("keydown", (e) => {
        const i = tabs.indexOf(tab)
        const map = {
          ArrowRight: () => tabs[(i + 1) % tabs.length],
          ArrowLeft: () => tabs[(i - 1 + tabs.length) % tabs.length],
          Home: () => tabs[0],
          End: () => tabs[tabs.length - 1],
        }
        const next = map[e.key] && map[e.key]()
        if (next) {
          e.preventDefault()
          select(next, true)
        }
      })
    }
  }

  /* ---------- toasts ---------- */
  const region = document.querySelector(".toasts")
  const icons = {
    ok: '<svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M8.5 12.5l2.5 2.5 4.5-5.5"/></svg>',
    err: '<svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><polygon points="7.9 2 16.1 2 22 7.9 22 16.1 16.1 22 7.9 22 2 16.1 2 7.9"/><line x1="12" y1="8" x2="12" y2="13"/><circle cx="12" cy="16.5" r="0.5" fill="currentColor"/></svg>',
  }
  const copy = {
    ok: { cls: "toast--ok", text: "Fuel-up saved. Statistics recomputed." },
    err: { cls: "toast--err", text: "Save failed. Your entry was not stored — try again." },
  }
  const dismiss = (el) => {
    el.classList.add("is-leaving")
    setTimeout(() => el.remove(), 200)
  }
  const spawn = (kind) => {
    const t = document.createElement("div")
    t.className = `toast ${copy[kind].cls}`
    t.innerHTML = `${icons[kind]}<p class="small">${copy[kind].text}</p>`
    const close = document.createElement("button")
    close.className = "btn btn--ghost toast__close"
    close.type = "button"
    close.setAttribute("aria-label", "Dismiss notification")
    close.innerHTML =
      '<svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18"/></svg>'
    close.addEventListener("click", () => dismiss(t))
    t.appendChild(close)
    let timer = setTimeout(() => dismiss(t), 6000)
    const hold = () => clearTimeout(timer)
    const release = () => {
      timer = setTimeout(() => dismiss(t), 6000)
    }
    t.addEventListener("pointerenter", hold)
    t.addEventListener("pointerleave", release)
    t.addEventListener("focusin", hold)
    t.addEventListener("focusout", release)
    region.appendChild(t)
  }
  for (const btn of document.querySelectorAll("[data-toast]"))
    btn.addEventListener("click", () => spawn(btn.dataset.toast))

  /* ---------- chart <-> table coordination (signature interaction) ---------- */
  const live = document.getElementById("chart-live")
  const link = (id, cls, on) => {
    const el = document.getElementById(id)
    if (el) el.classList.toggle(cls, on)
  }
  for (const pt of document.querySelectorAll(".pt[data-row]")) {
    const on = () => {
      link(pt.dataset.row, "is-linked", true)
      if (live) live.textContent = `Highlighted: ${pt.getAttribute("aria-label")}`
    }
    const off = () => {
      link(pt.dataset.row, "is-linked", false)
      if (live) live.textContent = ""
    }
    pt.addEventListener("pointerenter", on)
    pt.addEventListener("pointerleave", off)
    pt.addEventListener("focus", on)
    pt.addEventListener("blur", off)
  }
  for (const row of document.querySelectorAll("tr[data-point]")) {
    const on = () => link(row.dataset.point, "is-linked", true)
    const off = () => link(row.dataset.point, "is-linked", false)
    row.addEventListener("pointerenter", on)
    row.addEventListener("pointerleave", off)
    row.addEventListener("focus", on)
    row.addEventListener("blur", off)
  }

  /* ---------- standalone showcase theme switcher fallback (when app.js/Alpine is not loaded) ---------- */
  if (!document.body.hasAttribute("data-fueltracker-showcase")) {
    const storageKey = "fueltracker-theme"
    const buttons = [...document.querySelectorAll("[data-theme-choice]")]
    const readMode = () => {
      try {
        const stored = window.localStorage.getItem(storageKey)
        if (stored === "light" || stored === "dark") return stored
      } catch {
        // Ignore restricted storage environments.
      }
      return "system"
    }
    const apply = (mode, persist) => {
      if (mode === "light" || mode === "dark") document.documentElement.dataset.theme = mode
      else delete document.documentElement.dataset.theme
      if (persist) {
        try {
          if (mode === "system") window.localStorage.removeItem(storageKey)
          else window.localStorage.setItem(storageKey, mode)
        } catch {
          // Ignore restricted storage environments.
        }
      }
      for (const btn of buttons) {
        const active = btn.dataset.themeChoice === mode
        btn.setAttribute("aria-pressed", String(active))
        btn.classList.toggle("is-selected", active)
      }
    }
    apply(readMode(), false)
    for (const btn of buttons)
      btn.addEventListener("click", () => apply(btn.dataset.themeChoice || "system", true))
  }
})()
