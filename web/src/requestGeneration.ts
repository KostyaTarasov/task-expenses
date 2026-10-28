export class RequestGeneration {
  private generation = 0
  private key = ''
  private active = true
  select(key: string) { if (key !== this.key) { this.key = key; this.generation++ } }
  begin(key = this.key) {
    if (!this.active || key !== this.key) return () => false
    const request = ++this.generation
    return () => this.active && request === this.generation && key === this.key
  }
  invalidate() { this.generation++ }
  activate() { this.active = true }
  close() { this.active = false; this.invalidate() }
}
