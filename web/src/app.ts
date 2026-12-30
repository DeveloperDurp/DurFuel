import Alpine from "@alpinejs/csp"
import { Chart, registerables } from "chart.js"
import htmx from "htmx.org"
import { destroyStatisticsCharts, registerAlpineComponents } from "./alpine-components"

Chart.register(...registerables)

const swappableErrorStatuses = new Set([400, 403, 409, 412, 413, 422])

const csrfToken = (): string | undefined =>
  document.querySelector<HTMLMetaElement>('meta[name="csrf-token"]')?.content

const renderFallbackError = (target: HTMLElement | null, message: string): void => {
  if (!target) return
  const box = document.createElement("section")
  box.className = "panel alert alert--error stack"
  box.setAttribute("role", "alert")
  box.setAttribute("data-htmx-fallback-error", "true")
  const title = document.createElement("h2")
  title.className = "h3"
  title.textContent = "Request failed"
  const body = document.createElement("p")
  body.textContent = message
  box.append(title, body)
  if (target === document.body || target.querySelector("form")) {
    const region = target.querySelector("main") ?? target
    region.querySelector("[data-htmx-fallback-error]")?.remove()
    region.prepend(box)
    return
  }
  target.replaceChildren(box)
}

const installHtmxHooks = (): void => {
  htmx.config.selfRequestsOnly = true
  htmx.config.includeIndicatorStyles = false

  document.body.addEventListener("htmx:configRequest", (event) => {
    const token = csrfToken()
    if (token && event instanceof CustomEvent) {
      const detail: { headers?: Record<string, string> } = event.detail
      detail.headers = { ...detail.headers, "X-CSRF-Token": token }
    }
  })

  document.body.addEventListener("htmx:beforeSwap", (event) => {
    if (!(event instanceof CustomEvent)) return
    const detail = event.detail as {
      xhr?: XMLHttpRequest
      shouldSwap?: boolean
      isError?: boolean
    }
    const status = detail.xhr?.status ?? 0
    const contentType = detail.xhr?.getResponseHeader("Content-Type") ?? ""
    if (swappableErrorStatuses.has(status) && contentType.includes("text/html")) {
      detail.shouldSwap = true
      detail.isError = false
    }
  })

  document.body.addEventListener("htmx:responseError", (event) => {
    if (event.target instanceof HTMLElement) event.target.setAttribute("aria-busy", "false")
    if (!(event instanceof CustomEvent)) return
    const detail = event.detail as { xhr?: XMLHttpRequest; target?: HTMLElement }
    const status = detail.xhr?.status ?? 0
    const message =
      status === 413
        ? "The uploaded file exceeds the server request size limit."
        : "The request could not be completed. Check your input and try again."
    renderFallbackError(detail.target ?? null, message)
  })

  document.body.addEventListener("htmx:sendError", (event) => {
    if (event.target instanceof HTMLElement) event.target.setAttribute("aria-busy", "false")
    if (!(event instanceof CustomEvent)) return
    const detail = event.detail as { target?: HTMLElement }
    renderFallbackError(
      detail.target ?? null,
      "Unable to reach the server. Check your connection and try again.",
    )
  })

  document.body.addEventListener("htmx:beforeCleanupElement", (event) => {
    if (event.target instanceof HTMLElement) destroyStatisticsCharts(event.target)
  })
}

const init = (): void => {
  if (document.documentElement.getAttribute("data-fueltracker-initialized") === "true") return
  document.documentElement.setAttribute("data-fueltracker-initialized", "true")
  registerAlpineComponents()
  installHtmxHooks()
  Alpine.start()
  document.documentElement.setAttribute("data-fueltracker-ready", "true")
  document.documentElement.setAttribute("data-htmx-ready", "true")
}

if (document.readyState === "loading")
  document.addEventListener("DOMContentLoaded", init, { once: true })
else init()
