/* gen.sh が pagehost.c に差し込む口。頁の sara を標準入力から読む。
   暴走した頁が部屋を巻き込まないよう、読む前に自分のメモリと CPU に上限をかける。 */
#include <sys/resource.h>

static void port_limit(int what, rlim_t max) {
  struct rlimit r = { max, max };
  if (setrlimit(what, &r) != 0) pn_fail("上限をかけられません");
}

static pn_val port_read_user(void) {
  enum { MAX = 512 * 1024 };
  static char buf[MAX + 1];
  port_limit(RLIMIT_AS, (rlim_t)64 << 20);
  port_limit(RLIMIT_CPU, 2);
  port_limit(RLIMIT_CORE, 0);
  size_t n = fread(buf, 1, sizeof buf, stdin);
  if (n > MAX) pn_fail("ページが大きすぎます");
  return pn_const_str(buf, n);
}
