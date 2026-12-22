import Alpine from "@alpinejs/csp"
import { Chart, type ChartConfiguration, type ChartDataset } from "chart.js"

type AlpineElement = { readonly $el: HTMLElement }

type DialogComponent = {
  openState: boolean
  init: (this: AlpineElement & DialogComponent) => void
  open: (this: AlpineElement & DialogComponent) => void
  close: (this: AlpineElement & DialogComponent) => void
  toggle: (this: AlpineElement & DialogComponent) => void
}

type ShellComponent = {
  readonly ready: boolean
}

type ThemeMode = "system" | "light" | "dark"

type ThemeSwitcherComponent = {
  mode: ThemeMode
  readonly isSystem: string
  readonly isLight: string
  readonly isDark: string
  readonly systemClass: string
  readonly lightClass: string
  readonly darkClass: string
  init: () => void
  destroy: () => void
  selectSystem: () => void
  selectLight: () => void
  selectDark: () => void
}

type MobileNavComponent = {
  open: boolean
  readonly expandedText: string
  readonly navClass: string
  toggle: () => void
  close: () => void
}

type DismissibleComponent = {
  visible: boolean
  dismiss: () => void
}

type AuthFormComponent = {
  showPassword: boolean
  submitting: boolean
  readonly passwordInputType: string
  readonly toggleLabel: string
  togglePassword: () => void
  startSubmit: () => void
}

type VehicleFilterComponent = {
  filter: "all" | "active" | "retired"
  readonly isAll: string
  readonly isActive: string
  readonly isRetired: string
  readonly allClass: string
  readonly activeClass: string
  readonly retiredClass: string
  readonly showActiveCard: boolean
  readonly showRetiredCard: boolean
  showAll: () => void
  showActive: () => void
  showRetired: () => void
}

type VehicleFormComponent = {
  initialMode: string
  mode: string
  isEdit: boolean
  submitting: boolean
  readonly modeChanged: boolean
  init: (this: AlpineElement & VehicleFormComponent) => void
  startSubmit: () => void
  finishSubmit: () => void
}

type FuelEntryFormComponent = {
  mode: string
  status: string
  volume: string
  unitPrice: string
  currency: string
  submitting: boolean
  readonly showPurchaseFields: boolean
  readonly isMissed: boolean
  readonly isOdometer: boolean
  readonly isTrip: boolean
  readonly notSubmitting: boolean
  readonly hasEstimate: boolean
  readonly estimatedTotal: string
  init: (this: AlpineElement & FuelEntryFormComponent) => void
  startSubmit: () => void
  finishSubmit: () => void
}

type CSVUploadFormComponent = {
  uploading: boolean
  fileName: string
  fileSizeLabel: string
  tooLarge: boolean
  readonly hasFile: boolean
  readonly fileSummary: string
  onFileChange: (event: Event) => void
  startUpload: () => void
  beginUpload: () => void
  finishUpload: () => void
}

type CopyControlComponent = {
  copied: boolean
  defaultLabel: string
  readonly label: string
  init: (this: AlpineElement & CopyControlComponent) => void
  copy: (this: AlpineElement & CopyControlComponent) => void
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

const formatTwo = (value: number): string => {
  if (!Number.isFinite(value)) return ""
  const rounded = Math.round(value * 100) / 100
  return rounded.toFixed(2).replace(/\.?0+$/, "")
}

const parseChartNumber = (raw: string | undefined): number => {
  if (!raw) return Number.NaN
  const value = Number(raw)
  return Number.isFinite(value) ? value : Number.NaN
}

const pointData = (points: readonly ReportPoint[]): number[] =>
  points.map((point) => (point.gap ? Number.NaN : parseChartNumber(point.value)))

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
  pointBorderColor: color,
  pointBackgroundColor: color,
  borderDash: dash,
  borderWidth: 2,
  pointStyle,
  pointRadius: 4,
  pointHoverRadius: 6,
  spanGaps: false,
  tension: 0.15,
})

const THEME_STORAGE_KEY = "fueltracker-theme"
const THEME_CHANGE_EVENT = "fueltracker:theme-change"

const readThemeMode = (): ThemeMode => {
  try {
    const stored = window.localStorage.getItem(THEME_STORAGE_KEY)
    if (stored === "light" || stored === "dark") return stored
  } catch {
    // Ignore storage access errors in privacy-restricted environments.
  }
  return "system"
}

const applyThemeMode = (mode: ThemeMode, persist: boolean): void => {
  if (mode === "light" || mode === "dark") {
    document.documentElement.dataset["theme"] = mode
  } else {
    delete document.documentElement.dataset["theme"]
  }
  if (persist) {
    try {
      if (mode === "system") window.localStorage.removeItem(THEME_STORAGE_KEY)
      else window.localStorage.setItem(THEME_STORAGE_KEY, mode)
    } catch {
      // Ignore storage access errors in privacy-restricted environments.
    }
  }
  document.dispatchEvent(new CustomEvent(THEME_CHANGE_EVENT, { detail: { mode } }))
}

type ChartThemePalette = {
  readonly green: string
  readonly slate: string
  readonly amber: string
  readonly red: string
  readonly border: string
  readonly borderStrong: string
  readonly ink: string
  readonly ink2: string
  readonly inkMuted: string
  readonly panelRaised: string
  readonly monoFont: string
}

const readChartPalette = (): ChartThemePalette => {
  const styles = getComputedStyle(document.documentElement)
  const monoFont = styles.getPropertyValue("--font-mono").trim() || "monospace"
  if (window.matchMedia("(forced-colors: active)").matches) {
    const bodyStyles = getComputedStyle(document.body)
    const canvasText = bodyStyles.color || "CanvasText"
    const canvasBg = bodyStyles.backgroundColor || "Canvas"
    return {
      green: canvasText,
      slate: canvasText,
      amber: canvasText,
      red: canvasText,
      border: canvasText,
      borderStrong: canvasText,
      ink: canvasText,
      ink2: canvasText,
      inkMuted: canvasText,
      panelRaised: canvasBg,
      monoFont,
    }
  }
  return {
    green: styles.getPropertyValue("--chart-1").trim() || "#136332",
    slate: styles.getPropertyValue("--chart-2").trim() || "#3b4640",
    amber: styles.getPropertyValue("--chart-3").trim() || "#c07f10",
    red: styles.getPropertyValue("--chart-4").trim() || "#c93a32",
    border: styles.getPropertyValue("--border").trim() || "#d3dbd6",
    borderStrong: styles.getPropertyValue("--border-strong").trim() || "#79867e",
    ink: styles.getPropertyValue("--ink").trim() || "#1a2420",
    ink2: styles.getPropertyValue("--ink-2").trim() || "#40514a",
    inkMuted: styles.getPropertyValue("--ink-3").trim() || "#5f6e67",
    panelRaised: styles.getPropertyValue("--panel-raised").trim() || "#ffffff",
    monoFont,
  }
}

const setDatasetColor = (dataset: ChartDataset<"line"> | undefined, color: string): void => {
  if (!dataset) return
  dataset.borderColor = color
  dataset.backgroundColor = color
  dataset.pointBorderColor = color
  dataset.pointBackgroundColor = color
}

const syncChartTheme = (chart: Chart<"line">, kind: string): void => {
  const palette = readChartPalette()
  const datasets = chart.data.datasets
  if (kind === "months") {
    setDatasetColor(datasets[0], palette.slate)
    setDatasetColor(datasets[1], palette.amber)
  } else if (kind === "price" || kind === "cost") {
    setDatasetColor(datasets[0], kind === "price" ? palette.red : palette.amber)
  } else {
    setDatasetColor(datasets[0], palette.green)
  }
  const legendLabels = chart.options.plugins?.legend?.labels
  if (legendLabels) legendLabels.color = palette.inkMuted
  const tooltip = chart.options.plugins?.tooltip
  if (tooltip) {
    tooltip.backgroundColor = palette.panelRaised
    tooltip.titleColor = palette.ink
    tooltip.bodyColor = palette.ink2
    tooltip.borderColor = palette.borderStrong
    tooltip.borderWidth = 1
  }
  const scales = chart.options.scales
  const xScale = scales?.["x"]
  if (xScale) {
    if (xScale.grid) xScale.grid.color = palette.border
    if (xScale.ticks) xScale.ticks.color = palette.inkMuted
  }
  const yScale = scales?.["y"]
  if (yScale) {
    if (yScale.grid) yScale.grid.color = palette.border
    if (yScale.ticks) yScale.ticks.color = palette.inkMuted
  }
  chart.update("resize")
}

const chartConfig = (
  canvas: HTMLCanvasElement,
  payload: ReportPayload,
): ChartConfiguration<"line"> => {
  const kind = canvas.dataset["chart"] ?? "interval"
  const root = canvas.closest<HTMLElement>("[data-chart-payload]")
  const raw = root?.dataset["chartPayload"]
  const palette = readChartPalette()
  const { green, slate, amber, red } = palette
  const points =
    kind === "rolling"
      ? payload.rolling
      : kind === "odometer"
        ? payload.odometer
        : payload.chart.points
  const labels = points.map((point) => point.label)
  const seriesLabel =
    kind === "rolling"
      ? "Rolling economy"
      : kind === "odometer"
        ? "Odometer"
        : kind === "economy"
          ? "Economy"
          : "Interval economy"
  const datasets: ChartDataset<"line", number[]>[] = [
    series(seriesLabel, pointData(points), green, [], "circle"),
  ]
  if (kind === "months") {
    const monthLabels = payload.months.map((month) => month.label)
    datasets.splice(
      0,
      1,
      series(
        "Distance",
        payload.months.map((month) => parseChartNumber(month.distance)),
        slate,
        [6, 4],
        "rect",
      ),
      series(
        "Volume",
        payload.months.map((month) => parseChartNumber(month.fuel)),
        amber,
        [2, 4],
        "triangle",
      ),
    )
    return {
      type: "line",
      data: { labels: monthLabels, datasets },
      options: options(canvas, raw, kind, payload.months.length <= 1),
    }
  }
  if (kind === "price" || kind === "cost") {
    const value = parseChartNumber(canvas.dataset["chartValue"])
    datasets.splice(
      0,
      1,
      series(
        kind === "price" ? "Average price" : "Cost per distance",
        [Number.isFinite(value) ? value : 0],
        kind === "price" ? red : amber,
        [8, 3, 2, 3],
        "rectRot",
      ),
    )
    return {
      type: "line",
      data: { labels: ["Summary"], datasets },
      options: options(canvas, raw, kind, true, Number.isFinite(value) ? value : 0),
    }
  }
  return {
    type: "line",
    data: { labels, datasets },
    options: options(canvas, raw, kind, points.length <= 1),
  }
}

const options = (
  canvas: HTMLCanvasElement,
  _payload: string | undefined,
  kind: string,
  singlePoint: boolean,
  singleValue?: number,
): ChartConfiguration<"line">["options"] => {
  const palette = readChartPalette()
  const { border, borderStrong, ink, ink2, inkMuted, panelRaised, monoFont } = palette
  const beginAtZero = kind === "price" || kind === "cost" || kind === "months"
  const suggestedMax =
    singlePoint && singleValue !== undefined
      ? Math.max(0.1, Math.ceil(singleValue * 20) / 10)
      : undefined
  return {
    responsive: true,
    maintainAspectRatio: false,
    animation: window.matchMedia("(prefers-reduced-motion: reduce)").matches
      ? false
      : { duration: 240 },
    plugins: {
      legend: {
        display: true,
        labels: {
          usePointStyle: true,
          color: inkMuted,
          font: { family: monoFont, size: 12 },
        },
      },
      tooltip: {
        enabled: true,
        backgroundColor: panelRaised,
        titleColor: ink,
        bodyColor: ink2,
        borderColor: borderStrong,
        borderWidth: 1,
        callbacks: {
          label: (context) => {
            const label = context.dataset.label ? `${context.dataset.label}: ` : ""
            const y = context.parsed.y
            return y === null ? label : `${label}${formatTwo(y)}`
          },
        },
      },
    },
    scales: {
      x: {
        grid: { color: border },
        ticks: { color: inkMuted, font: { family: monoFont, size: 11 } },
      },
      y: {
        beginAtZero,
        suggestedMax,
        grid: { color: border },
        ticks: {
          color: inkMuted,
          font: { family: monoFont, size: 11 },
          precision: 2,
          maxTicksLimit: 6,
          callback: (value, index, ticks) => {
            const label = formatTwo(Number(value))
            if (index > 0 && ticks[index - 1]) {
              const prev = formatTwo(Number(ticks[index - 1]?.value))
              if (prev === label) return ""
            }
            return label
          },
        },
      },
    },
    interaction: { intersect: false, mode: "index" },
    onHover: (_event, elements) => {
      if (elements[0]) linkPoint(canvas, elements[0].index)
    },
  }
}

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

const formatBytes = (bytes: number): string => {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KiB`
  return `${(bytes / (1024 * 1024)).toFixed(2)} MiB`
}

type StatisticsChart = { init: (this: AlpineElement) => void; destroy: () => void }

const chartCleanups = new Map<HTMLElement, () => void>()

export const destroyStatisticsCharts = (target: HTMLElement): void => {
  chartCleanups.forEach((cleanup, shell) => {
    if (shell === target || target.contains(shell)) cleanup()
  })
}

export const registerAlpineComponents = (): void => {
  Alpine.data("fueltrackerShell", (): ShellComponent => ({ ready: true }))
  Alpine.data("statisticsCharts", (): ShellComponent => ({ ready: true }))

  Alpine.data("themeSwitcher", (): ThemeSwitcherComponent => {
    let mediaQuery: MediaQueryList | undefined
    let onMediaChange: (() => void) | undefined
    let onStorage: ((event: StorageEvent) => void) | undefined
    return {
      mode: readThemeMode(),
      get isSystem() {
        return this.mode === "system" ? "true" : "false"
      },
      get isLight() {
        return this.mode === "light" ? "true" : "false"
      },
      get isDark() {
        return this.mode === "dark" ? "true" : "false"
      },
      get systemClass() {
        return this.mode === "system" ? "is-selected" : ""
      },
      get lightClass() {
        return this.mode === "light" ? "is-selected" : ""
      },
      get darkClass() {
        return this.mode === "dark" ? "is-selected" : ""
      },
      init() {
        this.mode = readThemeMode()
        applyThemeMode(this.mode, false)
        mediaQuery = window.matchMedia("(prefers-color-scheme: dark)")
        onMediaChange = () => {
          if (this.mode === "system") {
            document.dispatchEvent(
              new CustomEvent(THEME_CHANGE_EVENT, { detail: { mode: "system" } }),
            )
          }
        }
        mediaQuery.addEventListener("change", onMediaChange)
        onStorage = (event: StorageEvent) => {
          if (event.key !== null && event.key !== THEME_STORAGE_KEY) return
          this.mode = readThemeMode()
          applyThemeMode(this.mode, false)
        }
        window.addEventListener("storage", onStorage)
      },
      destroy() {
        if (mediaQuery && onMediaChange) mediaQuery.removeEventListener("change", onMediaChange)
        if (onStorage) window.removeEventListener("storage", onStorage)
      },
      selectSystem() {
        this.mode = "system"
        applyThemeMode("system", true)
      },
      selectLight() {
        this.mode = "light"
        applyThemeMode("light", true)
      },
      selectDark() {
        this.mode = "dark"
        applyThemeMode("dark", true)
      },
    }
  })

  Alpine.data(
    "mobileNav",
    (): MobileNavComponent => ({
      open: false,
      get expandedText() {
        return this.open ? "true" : "false"
      },
      get navClass() {
        return this.open ? "is-open" : ""
      },
      toggle() {
        this.open = !this.open
      },
      close() {
        this.open = false
      },
    }),
  )

  Alpine.data(
    "dismissible",
    (): DismissibleComponent => ({
      visible: true,
      dismiss() {
        this.visible = false
      },
    }),
  )

  Alpine.data(
    "authForm",
    (): AuthFormComponent => ({
      showPassword: false,
      submitting: false,
      get passwordInputType() {
        return this.showPassword ? "text" : "password"
      },
      get toggleLabel() {
        return this.showPassword ? "Hide" : "Show"
      },
      togglePassword() {
        this.showPassword = !this.showPassword
      },
      startSubmit() {
        this.submitting = true
      },
    }),
  )

  Alpine.data(
    "vehicleFilter",
    (): VehicleFilterComponent => ({
      filter: "all",
      get isAll() {
        return this.filter === "all" ? "true" : "false"
      },
      get isActive() {
        return this.filter === "active" ? "true" : "false"
      },
      get isRetired() {
        return this.filter === "retired" ? "true" : "false"
      },
      get allClass() {
        return this.filter === "all" ? "is-selected" : ""
      },
      get activeClass() {
        return this.filter === "active" ? "is-selected" : ""
      },
      get retiredClass() {
        return this.filter === "retired" ? "is-selected" : ""
      },
      get showActiveCard() {
        return this.filter === "all" || this.filter === "active"
      },
      get showRetiredCard() {
        return this.filter === "all" || this.filter === "retired"
      },
      showAll() {
        this.filter = "all"
      },
      showActive() {
        this.filter = "active"
      },
      showRetired() {
        this.filter = "retired"
      },
    }),
  )

  Alpine.data(
    "vehicleForm",
    (): VehicleFormComponent => ({
      initialMode: "odometer",
      mode: "odometer",
      isEdit: false,
      submitting: false,
      init() {
        const initial = this.$el.dataset["initialMode"]
        if (initial) {
          this.initialMode = initial
          this.mode = initial
        }
        this.isEdit = this.$el.dataset["isEdit"] === "true"
      },
      get modeChanged() {
        return this.isEdit && this.mode !== this.initialMode
      },
      startSubmit() {
        this.submitting = true
      },
      finishSubmit() {
        this.submitting = false
      },
    }),
  )

  Alpine.data(
    "fuelEntryForm",
    (): FuelEntryFormComponent => ({
      mode: "odometer",
      status: "full",
      volume: "",
      unitPrice: "",
      currency: "",
      submitting: false,
      init() {
        const mode = this.$el.dataset["initialMode"]
        const status = this.$el.dataset["initialStatus"]
        if (mode) this.mode = mode
        if (status) this.status = status
        this.volume = this.$el.dataset["initialVolume"] ?? ""
        this.unitPrice = this.$el.dataset["initialPrice"] ?? ""
        this.currency = this.$el.dataset["initialCurrency"] ?? ""
      },
      get showPurchaseFields() {
        return this.status !== "missed"
      },
      get isMissed() {
        return this.status === "missed"
      },
      get isOdometer() {
        return this.mode !== "trip"
      },
      get isTrip() {
        return this.mode === "trip"
      },
      get notSubmitting() {
        return !this.submitting
      },
      get hasEstimate() {
        if (this.status === "missed") return false
        const volume = Number(this.volume)
        const price = Number(this.unitPrice)
        return Number.isFinite(volume) && Number.isFinite(price) && volume > 0 && price > 0
      },
      get estimatedTotal() {
        const volume = Number(this.volume)
        const price = Number(this.unitPrice)
        if (!Number.isFinite(volume) || !Number.isFinite(price) || volume <= 0 || price <= 0)
          return ""
        const total = (volume * price).toFixed(2)
        const code = this.currency.trim().toUpperCase()
        return code ? `${code} ${total}` : total
      },
      startSubmit() {
        this.submitting = true
      },
      finishSubmit() {
        this.submitting = false
      },
    }),
  )

  Alpine.data(
    "csvUploadForm",
    (): CSVUploadFormComponent => ({
      uploading: false,
      fileName: "",
      fileSizeLabel: "",
      tooLarge: false,
      get hasFile() {
        return this.fileName.length > 0
      },
      get fileSummary() {
        if (!this.fileName) return ""
        const warning = this.tooLarge ? " — exceeds 10 MiB limit" : ""
        return `Selected: ${this.fileName} (${this.fileSizeLabel})${warning}`
      },
      onFileChange(event: Event) {
        const target = event.target
        if (!(target instanceof HTMLInputElement)) return
        const file = target.files?.item(0)
        if (!file) {
          this.fileName = ""
          this.fileSizeLabel = ""
          this.tooLarge = false
          return
        }
        this.fileName = file.name
        this.fileSizeLabel = formatBytes(file.size)
        this.tooLarge = file.size > 10 * 1024 * 1024
      },
      startUpload() {
        this.uploading = true
      },
      beginUpload() {
        this.uploading = true
        const preview = document.getElementById("csv-preview")
        if (preview) preview.replaceChildren()
      },
      finishUpload() {
        this.uploading = false
      },
    }),
  )

  Alpine.data(
    "copyControl",
    (): CopyControlComponent => ({
      copied: false,
      defaultLabel: "Copy",
      init() {
        if (document.getElementById("pat-secret")) history.replaceState(null, "", "/tokens")
        const buttonLabel = this.$el.querySelector<HTMLElement>("button span[x-text]")
        if (buttonLabel?.textContent?.trim()) this.defaultLabel = buttonLabel.textContent.trim()
      },
      get label() {
        return this.copied ? "Copied" : this.defaultLabel
      },
      copy() {
        const sourceId = this.$el.dataset["copySource"]
        const source = sourceId ? document.getElementById(sourceId) : null
        const text =
          source instanceof HTMLInputElement ? source.value : (source?.textContent ?? "").trim()
        if (!text || !navigator.clipboard) return
        void navigator.clipboard.writeText(text).then(() => {
          this.copied = true
          window.setTimeout(() => {
            this.copied = false
          }, 2500)
        })
      },
    }),
  )

  Alpine.data(
    "fueltrackerDialog",
    (): DialogComponent => ({
      openState: false,
      init() {
        const dialog = this.$el.querySelector<HTMLDialogElement>("dialog")
        if (dialog) this.openState = dialog.open
      },
      open() {
        const dialog = this.$el.querySelector<HTMLDialogElement>("dialog")
        if (dialog && !dialog.open) {
          dialog.showModal()
          this.openState = true
        }
      },
      close() {
        const dialog = this.$el.querySelector<HTMLDialogElement>("dialog")
        if (dialog?.open) dialog.close()
        this.openState = false
      },
      toggle() {
        if (this.openState) this.close()
        else this.open()
      },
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
        const kind = canvas.dataset["chart"] ?? "interval"
        chart = new Chart(canvas, chartConfig(canvas, payload))
        canvas.dataset["chartReady"] = "true"
        canvas.dataset["chartInstance"] = String(chart.id)
        removeLinks = installTableLinks(currentShell)
        const resize = new ResizeObserver(() => chart?.resize())
        resize.observe(currentShell)
        const refreshTheme = () => {
          if (chart) syncChartTheme(chart, kind)
        }
        const mediaQuery = window.matchMedia("(prefers-color-scheme: dark)")
        const forcedColorsQuery = window.matchMedia("(forced-colors: active)")
        const printQuery = window.matchMedia("print")
        mediaQuery.addEventListener("change", refreshTheme)
        forcedColorsQuery.addEventListener("change", refreshTheme)
        document.addEventListener(THEME_CHANGE_EVENT, refreshTheme)
        const print = () => {
          chart?.resize()
          refreshTheme()
        }
        printQuery.addEventListener("change", print)
        window.addEventListener("beforeprint", print)
        window.addEventListener("afterprint", print)
        const cleanup = () => {
          removeLinks?.()
          resize.disconnect()
          mediaQuery.removeEventListener("change", refreshTheme)
          forcedColorsQuery.removeEventListener("change", refreshTheme)
          printQuery.removeEventListener("change", print)
          document.removeEventListener(THEME_CHANGE_EVENT, refreshTheme)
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
