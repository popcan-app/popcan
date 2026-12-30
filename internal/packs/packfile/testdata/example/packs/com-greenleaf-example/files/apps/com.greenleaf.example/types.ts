export interface Node {
  text?: string
  resource?: string
  children?: Node[]
}

export interface Promo {
  title: string
  until: string
}
