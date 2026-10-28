export class OperationKey {
  private value = ''
  get() {
    if (!this.value) {
      this.value = typeof crypto.randomUUID === 'function' ? crypto.randomUUID() : Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => byte.toString(16).padStart(2, '0')).join('')
    }
    return this.value
  }
}
