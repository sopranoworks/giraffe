// Where expressions and types meet declarations.

/** A regex and a division on one line. */
export const re = /ab+c\/{/gi, ratio = total / count / 2

export const tpl = `a ${b ? `nested ${c}` : '}'} {` + "}" + '{'
const brace = '{' // { a comment with a brace }
/* block comment with } */ export const after = 1

export const f = (a: number = defaults(1, [2, 3]), b?: Map<string, () => void>): Promise<Array<Array<number>>> =>
  compute(a)
export const g = <T,>(x: T): x is T => !!x
export const obj = { get v() { return 1 }, m(): void {}, [Symbol.iterator]: function* () {} } satisfies Iter
export const asConst = ['a', 'b'] as const
export const nonNull = maybe!.value! / 2
export let chained = a?.b?.[c]?.(d).export.default
export var loop = () => { for (let i = 0; i < n; i++) { if (i > 2 && i >> 1) continue } }

enum Bits { A = 1 << 0, B = 1 << 1, AB = A | B, Len = "abc".length, Neg = -1 }

export abstract class Shape<T extends object = {}> extends Base<T> implements HasArea, HasName {
  static readonly registry = new Map<string, Shape<any>>()
  private cache: { [k: string]: number } = {}
  protected abstract area(): number
  declare readonly kind: 'shape'
  @observable() accessor size = 1
  @debounce(100, { leading: true }) resize(w: number, h = w * 2): void {
    const s = `${w}x${h}`
  }
  [key: string]: unknown
  get name(): string { return this.#name }
  set name(v) { this.#name = v }
  #name = ''
  handler = (e: Event): void => { this.emit('x', e) }
  constructor(private readonly svc: Service, @inject(TOKEN) public other?: Other) {
    super()
  }
}

export interface Callable<T> {
  (x: T): T
  <U>(x: U): U
  new (x: T): Callable<T>
  readonly [index: number]: T
  method?<V extends keyof T>(k: V): T[V]
  in: 'query' | 'header'
  prop: { nested: (a: string) => { deep: boolean } }
}

export type Mapped<T> = { readonly [K in keyof T]?: T[K] extends Function ? never : T[K] }
export type Cond<T> = T extends string ? 'str' : T extends number ? 'num' : never
export type Fn = new (...args: any[]) => object

export function overloaded(a: string): string
export function overloaded(a: number): number
export function overloaded(a: any): any {
  return a
}

export declare namespace Outer.Inner {
  function deep(): void
  const value: number
}

declare global {
  interface Window { giraffe: unknown }
}

export default class {
}

export const last = (() => 1)()
