declare module "alpinejs" {
  type AlpineRuntime = {
    readonly config: { selfRequestsOnly: boolean }
    readonly data: (name: string, callback: () => unknown) => void
    readonly start: () => void
  }

  const Alpine: AlpineRuntime
  export default Alpine
}

declare module "@alpinejs/csp" {
  type AlpineRuntime = {
    readonly config: { selfRequestsOnly: boolean }
    readonly data: (name: string, callback: () => unknown) => void
    readonly start: () => void
  }

  const Alpine: AlpineRuntime
  export default Alpine
}
