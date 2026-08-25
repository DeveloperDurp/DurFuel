import Alpine from "@alpinejs/csp"
import { Chart, registerables } from "chart.js"
import htmx from "htmx.org"
import { createIcons, Fuel, X } from "lucide"
import { destroyStatisticsCharts, registerAlpineComponents } from "./alpine-components"

Chart.register(...registerables)

const csrfToken = (): string | undefined =>
  document.querySelector<HTMLMetaElement>('meta[name="csrf-token"]')?.content

const installHtmxHooks = (): void => {
  htmx.config.selfRequestsOnly = true
  document.body.addEventListener("htmx:configRequest", (event) => {
    const token = csrfToken()
    if (token && event instanceof CustomEvent) {
      const detail: { headers?: Record<string, string> } = event.detail
      detail.headers = { ...detail.headers, "X-CSRF-Token": token }
    }
  })
  document.body.addEventListener("htmx:responseError", (event) => {
    if (event.target instanceof HTMLElement) event.target.setAttribute("aria-busy", "false")
  })
  document.body.addEventListener("htmx:sendError", (event) => {
    if (event.target instanceof HTMLElement) event.target.setAttribute("aria-busy", "false")
  })
  document.body.addEventListener("htmx:afterSwap", (event) => {
    if (!(event.target instanceof HTMLElement)) return
    const reports = document.querySelectorAll<HTMLElement>("#statistics-report")
    if (reports.length > 1) {
      const replacement = reports[reports.length - 1]
      if (replacement) {
        replacement.remove()
        reports[0]?.replaceWith(replacement)
      }
    }
    const controls = document.querySelectorAll<HTMLElement>("form.report-controls")
    controls.forEach((control, index) => {
      if (index > 0) control.remove()
    })
    event.target
      .querySelector<HTMLElement>("[data-focus-after-swap]")
      ?.focus({ preventScroll: true })
  })
  document.body.addEventListener("htmx:beforeCleanupElement", (event) => {
    if (event.target instanceof HTMLElement) destroyStatisticsCharts(event.target)
  })
  document.body.addEventListener("htmx:afterSettle", (event) => {
    if (event.target instanceof HTMLElement)
      document.dispatchEvent(new CustomEvent("fueltracker:alpine-settle", { detail: event.target }))
  })
}

const installCopyButtons = (): void => {
  if (document.getElementById("pat-secret")) history.replaceState(null, "", "/tokens")
  for (const button of document.querySelectorAll<HTMLButtonElement>("[data-copy-from]")) {
    button.addEventListener("click", async () => {
      const id = button.dataset["copyFrom"]
      const input = id ? document.getElementById(id) : null
      if (!(input instanceof HTMLInputElement)) return
      await navigator.clipboard.writeText(input.value)
      button.textContent = "Copied"
    })
  }
}

const init = (): void => {
  if (document.documentElement.getAttribute("data-fueltracker-initialized") === "true") return
  document.documentElement.setAttribute("data-fueltracker-initialized", "true")
  registerAlpineComponents()
  installHtmxHooks()
  installCopyButtons()
  createIcons({ icons: { Fuel, X } })
  Alpine.start()
  document.documentElement.setAttribute("data-fueltracker-ready", "true")
  document.documentElement.setAttribute("data-htmx-ready", "true")
}

if (document.readyState === "loading")
  document.addEventListener("DOMContentLoaded", init, { once: true })
else init()
