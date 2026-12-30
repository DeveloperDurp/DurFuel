declare module "@alpinejs/csp" {
  type AlpineRuntime = {
    readonly data: (name: string, callback: () => unknown) => void
    readonly start: () => void
  }

  const Alpine: AlpineRuntime
  export default Alpine
}
