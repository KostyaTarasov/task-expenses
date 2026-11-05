export class OperationKey {
  private value = ''
  private readonly values = new Map<string, string>()

  get() {
    if (!this.value) {
      this.value = this.create()
    }
    return this.value
  }

  getFor(request: string) {
    let value = this.values.get(request)
    if (!value) {
      value = this.create()
      this.values.set(request, value)
    }
    return value
  }

  private create() {
    return typeof crypto.randomUUID === 'function' ? crypto.randomUUID() : Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => byte.toString(16).padStart(2, '0')).join('')
  }
}
