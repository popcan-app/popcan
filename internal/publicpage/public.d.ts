declare module "popcan/public" {
  const value: unique symbol
  const left: unique symbol
  /** What a value must look like. It is also the TypeScript type of the value. */
  export interface Schema<T> {
    readonly [value]?: T
  }
  export interface Optional<T> extends Schema<T> {
    readonly [left]: true
  }
  type Infer<X> = X extends Schema<infer T> ? T : never
  type Left<P> = { [K in keyof P]: P[K] extends Optional<unknown> ? K : never }[keyof P]
  type Fields<P> = { [K in Exclude<keyof P, Left<P>>]: Infer<P[K]> } & { [K in Left<P>]?: Infer<P[K]> }
  /** Keeps "a" in an answer the word "a", where TypeScript would make it any string. */
  type Words<V> = V | object | null | undefined | void | Words<V>[] | { [key: string]: Words<V> }
  type Told = { description?: string }

  export const s: {
    string(o?: { minLength?: number; maxLength?: number } & Told): Schema<string>
    number(o?: { minimum?: number; maximum?: number } & Told): Schema<number>
    integer(o?: { minimum?: number; maximum?: number } & Told): Schema<number>
    boolean(o?: Told): Schema<boolean>
    any(o?: Told): Schema<any>
    array<T>(items: Schema<T>, o?: { maxItems?: number }): Schema<T[]>
    object<P extends Record<string, Schema<unknown>>>(props: P, o?: Told): Schema<Fields<P>>
    record<T>(values: Schema<T>): Schema<Record<string, T>>
    optional<T>(x: Schema<T>): Optional<T>
    nullable<T>(x: Schema<T>): Schema<T | null>
    enum<const V extends string | number>(values: V[]): Schema<V>
    literal<const V extends string | number | boolean>(value: V): Schema<V>
  }

  export interface ServerSpec<I, O> {
    why?: string
    /** What a visitor sends. */
    input: I
    /** What a visitor gets. */
    output: O
    needs?: string[]
    mutates?: boolean
  }
  /**
   * The only thing a visitor can call. It stays on the server with everything it uses; the component calls it by its name.
   * Export it where you declare it: export const ask = server({ ... }, (input) => ...).
   */
  export function server<I extends Schema<unknown>, O extends Schema<unknown>, V extends string | number | boolean>(
    spec: ServerSpec<I, O>,
    impl: (input: Infer<I>) => (Infer<O> & Words<V>) | Promise<Infer<O> & Words<V>>,
  ): (input: Infer<I>) => Promise<Infer<O>>

  export type Day = "mon" | "tue" | "wed" | "thu" | "fri" | "sat" | "sun"
  /** Written out in the file, so that the owner can see it. */
  export interface BookingOptions {
    zone: string
    days: Day[]
    from: string
    to: string
    minutes: number
    gapMinutes?: number
    noticeHours?: number
    aheadDays?: number
    perDay?: number
    /** The owner confirms each booking in the Inbox. true by default. */
    confirm?: boolean
    /** All-day events, such as birthdays, leave the day open. By default they close it. */
    allDayFree?: boolean
  }
  /** Free times in the owner's calendar and bookings there. No title or guest of an event ever reaches the page. */
  export function bookings(options: BookingOptions): {
    /** Needs calendar.free. The starts that are free, in seconds since 1970. */
    free(): number[]
    /**
     * Needs calendar.book and mutates. Claims the time in one step. link opens the page "Your booking" with the time, a calendar
     * file and "Cancel": the output of the function has it as link: s.optional(s.string()), and the page shows it to the visitor.
     */
    book(input: { start: number; name: string; note?: string }): {
      status: "booked" | "requested" | "taken"
      link?: string
    }
  }

  export const defineDatabase: typeof import("popcan").defineDatabase
}
