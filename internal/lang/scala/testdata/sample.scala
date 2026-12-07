package a.b
package c

import x.y

/** Doc for Foo.
  * more */
@deprecated("x", "1.0")
case class Foo[T <: Bar](val a: Int, private var b: String = "x", c: Long)(implicit ec: EC) extends Base(a) with Mixin[T] {
  // line comment
  protected[b] def m(x: Int)(implicit y: Y): Future[Int] = { g(x); z.h(1); new Q(2); k.v }
  @nowarn("cat=deprecation") override lazy val v1, v2: Int = 3
  private[this] var w = 1
  type T2 = Map[Int, String]
  def abs: Int
  val (p, q) = (1, 2)
  object Inner { def i = 1 }
}
object Foo extends App { given Ordering[Int] = ??? }
enum Color { case Red, Green }
