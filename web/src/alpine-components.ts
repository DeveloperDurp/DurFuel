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
  borderDash: dash,
  borderWidth: 2,
  pointStyle,
  pointRadius: 4,
  pointHoverRadius: 6,
  spanGaps: false,
  tension: 0.15,
})

const chartConfig = (
  canvas: HTMLCanvasElement,
  payload: ReportPayload,
): ChartConfiguration<"line"> => {
  const kind = canvas.dataset["chart"] ?? "interval"
  const root = canvas.closest<HTMLElement>("[data-chart-payload]")
  const raw = root?.dataset["chartPayload"]
  const colors = getComputedStyle(document.documentElement)
  const green = colors.getPropertyValue("--chart-1").trim() || "#136332"
  const slate = colors.getPropertyValue("--chart-2").trim() || "#3b4640"
  const amber = colors.getPropertyValue("--chart-3").trim() || "#c07f10"
  const red = colors.getPropertyValue("--chart-4").trim() || "#c93a32"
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
  const styles = getComputedStyle(document.documentElement)
  const border = styles.getPropertyValue("--border").trim() || "#d3dbd6"
  const inkMuted = styles.getPropertyValue("--ink-3").trim() || "#5f6e67"
  const monoFont = styles.getPropertyValue("--font-mono").trim() || "monospace"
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
