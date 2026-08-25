import Alpine from "@alpinejs/csp"
import { Chart, type ChartConfiguration, type ChartDataset } from "chart.js"

type DialogComponent = {
  readonly close: () => void
  readonly open: () => void
  readonly toggle: () => void
}

type ShellComponent = {
  readonly ready: boolean
}

type FuelEntryForm = {
  mode: string
  status: string
  submitting: boolean
}

type ReportPoint = { readonly label: string; readonly value: string; readonly gap?: string }
type ReportMonth = {
  readonly label: string
  readonly distance: string
  readonly fuel: string
  readonly spend: Readonly<Record<string, string>>
}
type ReportPayload = {
  readonly chart: { readonly points: readonly ReportPoint[] }
  readonly rolling: readonly ReportPoint[]
  readonly months: readonly ReportMonth[]
  readonly odometer: readonly ReportPoint[]
}

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null

const parsePayload = (raw: string): ReportPayload => {
  const value: unknown = JSON.parse(raw)
  if (!isRecord(value)) throw new Error("invalid report payload")
  const chart = value["chart"]
  const rolling = value["rolling"]
  const months = value["months"]
  const odometer = value["odometer"]
  if (
    !isRecord(chart) ||
    !Array.isArray(chart["points"]) ||
    !Array.isArray(rolling) ||
    !Array.isArray(months) ||
    !Array.isArray(odometer)
  )
    throw new Error("invalid report series")
  return {
    chart: { points: chart["points"] as ReportPoint[] },
    rolling: rolling as ReportPoint[],
    months: months as ReportMonth[],
    odometer: odometer as ReportPoint[],
  }
}

const pointData = (points: readonly ReportPoint[]): number[] =>
  points.map((point) => (point.gap ? Number.NaN : Number(point.value)))

const series = (
  label: string,
  data: number[],
  color: string,
  dash: number[],
  pointStyle: "circle" | "rect" | "triangle" | "rectRot",
): ChartDataset<"line", number[]> => ({
  label,
  data,
  borderColor: color,
  backgroundColor: color,
  borderDash: dash,
  pointStyle,
  pointRadius: 4,
  spanGaps: false,
})

const chartConfig = (
  canvas: HTMLCanvasElement,
  payload: ReportPayload,
): ChartConfiguration<"line"> => {
  const kind = canvas.dataset["chart"] ?? "interval"
  const root = canvas.closest<HTMLElement>("[data-chart-payload]")
  const raw = root?.dataset["chartPayload"]
  const colors = getComputedStyle(document.documentElement)
  const green = colors.getPropertyValue("--chart-1").trim()
  const slate = colors.getPropertyValue("--chart-2").trim()
  const amber = colors.getPropertyValue("--chart-3").trim()
  const red = colors.getPropertyValue("--chart-4").trim()
  const points =
    kind === "rolling"
      ? payload.rolling
      : kind === "odometer"
        ? payload.odometer
        : payload.chart.points
  const labels = points.map((point) => point.label)
  const datasets: ChartDataset<"line", number[]>[] = [
    series(kind, pointData(points), green, [], "circle"),
  ]
  if (kind === "months") {
    const monthLabels = payload.months.map((month) => month.label)
    datasets.splice(
      0,
      1,
      series(
        "Distance",
        payload.months.map((month) => Number(month.distance)),
        slate,
        [6, 4],
        "rect",
      ),
      series(
        "Volume",
        payload.months.map((month) => Number(month.fuel)),
        amber,
        [2, 4],
        "triangle",
      ),
    )
    return { type: "line", data: { labels: monthLabels, datasets }, options: options(canvas, raw) }
  }
  if (kind === "price" || kind === "cost") {
    const value = Number(canvas.dataset["chartValue"] ?? "0")
    datasets.splice(
      0,
      1,
      series(kind, [value], kind === "price" ? red : amber, [8, 3, 2, 3], "rectRot"),
    )
    return { type: "line", data: { labels: ["Summary"], datasets }, options: options(canvas, raw) }
  }
  return { type: "line", data: { labels, datasets }, options: options(canvas, raw) }
}

const options = (
  canvas: HTMLCanvasElement,
  _payload: string | undefined,
): ChartConfiguration<"line">["options"] => ({
  responsive: true,
  maintainAspectRatio: false,
  animation: window.matchMedia("(prefers-reduced-motion: reduce)").matches
    ? false
    : { duration: 240 },
  plugins: { legend: { display: true }, tooltip: { enabled: true } },
  interaction: { intersect: false, mode: "index" },
  onHover: (_event, elements) => {
    if (elements[0]) linkPoint(canvas, elements[0].index)
  },
})

const linkPoint = (canvas: HTMLCanvasElement, index: number): void => {
  const shell = canvas.closest<HTMLElement>(".chart-shell")
  if (!shell) return
  shell.querySelectorAll<HTMLElement>("[data-point-row]").forEach((row) => {
    row.classList.toggle("is-linked", row.dataset["pointRow"] === String(index))
  })
  shell.querySelectorAll<HTMLButtonElement>("[data-point-index]").forEach((point) => {
    point.classList.toggle("is-linked", point.dataset["pointIndex"] === String(index))
  })
  const live = shell.querySelector<HTMLElement>("[data-chart-live]")
  if (live) live.textContent = `Selected point ${index + 1}`
}

const installTableLinks = (shell: HTMLElement): (() => void) => {
  const handlers: Array<readonly [HTMLElement, EventListener]> = []
  shell.querySelectorAll<HTMLElement>("[data-point-row], [data-point-index]").forEach((element) => {
    const handler: EventListener = () =>
      linkPoint(
        shell.querySelector<HTMLCanvasElement>("canvas") ?? document.createElement("canvas"),
        Number(element.dataset["pointRow"] ?? element.dataset["pointIndex"] ?? "0"),
      )
    element.addEventListener("focus", handler)
    element.addEventListener("mouseenter", handler)
    handlers.push([element, handler])
  })
  return () =>
    handlers.forEach(([element, handler]) => {
      element.removeEventListener("focus", handler)
      element.removeEventListener("mouseenter", handler)
    })
}

type StatisticsChart = { init: () => void; destroy: () => void }
type AlpineElement = { readonly $el: HTMLElement }

const chartCleanups = new Map<HTMLElement, () => void>()

export const destroyStatisticsCharts = (target: HTMLElement): void => {
  chartCleanups.forEach((cleanup, shell) => {
    if (shell === target || target.contains(shell)) cleanup()
  })
}

export const registerAlpineComponents = (): void => {
  Alpine.data("fueltrackerShell", (): ShellComponent => ({ ready: true }))
  Alpine.data("statisticsCharts", (): ShellComponent => ({ ready: true }))
  Alpine.data(
    "fuelEntryForm",
    (): FuelEntryForm => ({ mode: "odometer", status: "full", submitting: false }),
  )
  Alpine.data(
    "fueltrackerDialog",
    (): DialogComponent => ({
      close: () => undefined,
      open: () => undefined,
      toggle: () => undefined,
    }),
  )
  Alpine.data("statisticsChart", (): StatisticsChart => {
    let chart: Chart<"line"> | undefined
    let removeLinks: (() => void) | undefined
    let shell: HTMLElement | undefined
    return {
      init(this: AlpineElement) {
        const currentShell = this.$el
        shell = currentShell
        const root = currentShell.closest<HTMLElement>("[data-chart-payload]")
        const canvas = currentShell.querySelector<HTMLCanvasElement>("canvas")
        const raw = root?.dataset["chartPayload"]
        if (!canvas || !raw) return
        const payload = parsePayload(raw)
        if (canvas.dataset["chart"] === "price" || canvas.dataset["chart"] === "cost")
          canvas.dataset["chartValue"] =
            currentShell
              .querySelector<HTMLElement>(".sr-only")
              ?.textContent?.split(":")
              .pop()
              ?.trim() ?? "0"
        chart = new Chart(canvas, chartConfig(canvas, payload))
        canvas.dataset["chartReady"] = "true"
        canvas.dataset["chartInstance"] = String(chart.id)
        removeLinks = installTableLinks(currentShell)
        const resize = new ResizeObserver(() => chart?.resize())
        resize.observe(currentShell)
        const print = () => chart?.resize()
        window.addEventListener("beforeprint", print)
        window.addEventListener("afterprint", print)
        const cleanup = () => {
          removeLinks?.()
          resize.disconnect()
          window.removeEventListener("beforeprint", print)
          window.removeEventListener("afterprint", print)
          chart?.destroy()
          chart = undefined
          delete canvas.dataset["chartReady"]
          delete canvas.dataset["chartInstance"]
          chartCleanups.delete(currentShell)
        }
        chartCleanups.set(currentShell, cleanup)
      },
      destroy: () => {
        if (shell) chartCleanups.get(shell)?.()
      },
    }
  })
}
