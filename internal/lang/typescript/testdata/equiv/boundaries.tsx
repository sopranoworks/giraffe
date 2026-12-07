// JSX text and expressions must be skipped exactly.
import * as React from 'react'

export function App({ title, items }: { title: string; items: string[] }) {
  const ref = React.useRef<HTMLDivElement>(null)
  return (
    <div className="a" data-x='b' onClick={() => go(1)} ref={ref}>
      Don't {title} & "quotes" // not a comment, /* nor this */
      <>{items.map((i) => <Item key={i} label={`${i}`} />)}</>
      {cond ? <A /> : <B>text with / slash</B>}
      <Comp<string> value="v" />
    </div>
  )
}

export const Generic = <T,>(x: T) => <span>{String(x)}</span>
export const less = a < b && c > d
export class Widget extends React.Component<Props, State> {
  render() {
    return <p>{this.props.text}</p>
  }
}
export const last = 1
