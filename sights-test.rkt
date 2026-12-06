;; sights.rkt の確かめ。racket sights-test.rkt
#lang racket/base
(require racket/dict)

(require rackunit "sights.rkt")

;; ── 位置 ───────────────────────────────────────────────────────────────

(let-values ([(shown omitted hint) (best-at-either-end '(1 2 3))])
  (check-equal? shown '(1 2 3))
  (check-equal? omitted 0)
  (check-false hint))

(let-values ([(shown omitted hint) (best-at-either-end '(1 2 3 4 5 6 7 8) #:head 2 #:tail 2)])
  (check-equal? shown '(1 2 7 8))
  (check-equal? omitted 4)
  (check-match hint (regexp #rx"4 件")))

(let-values ([(shown _ hint) (best-at-either-end '(1 2 3 4 5 6 7) #:next "watch_take で続きを")])
  (check-equal? shown '(1 2 3 5 6 7))
  (check-regexp-match #rx"watch_take" hint))

;; ── 断り方 ─────────────────────────────────────────────────────────────

(check-true (names-next-call "その下書きは無い(期限が切れたか、もう使った)。下書きからやりなおす"))
(check-true (names-next-call "sukhi に do: \"zzz\" は無い。あるのは: post / reply"))
(check-false (names-next-call "だめでした"))

(check-equal? (with-next-call "だめでした" "pomodoro" "get")
              "だめでした\n次は: { tool: \"pomodoro\", args: { do: \"get\" } } でもう一度(直したうえで)")
(check-equal? (with-next-call "下書きからやりなおす" "task") "下書きからやりなおす")

;; ── 待ち方 ─────────────────────────────────────────────────────────────

(check-equal? (wait-cost 5 2) 10)
(check-equal? (wait-cost 0) 0)

(let-values ([(mode reason) (how-to-wait 30000)])
  (check-equal? mode 'peek)
  (check-regexp-match #rx"wait" reason))
(let-values ([(mode reason) (how-to-wait #i8e7)])
  (check-equal? mode 'entrust)
  (check-regexp-match #rx"新しいことを始めない" reason))

;; ── 熟考 ───────────────────────────────────────────────────────────────

(define (grind n)
  (for/fold ([s (hasheq 'stage 'preparation 'attempts 0)]) ([_ (in-range n)])
    (incubate s #f)))

(check-equal? (dict-ref (grind max-attempts) 'stage) 'preparation)
(define set-aside (incubate (grind max-attempts) #f))
(check-equal? (dict-ref set-aside 'stage) 'incubation)
(check-regexp-match #rx"別のこと" (dict-ref set-aside 'advice))

(check-equal? (dict-ref (incubate (hasheq 'stage 'preparation 'attempts 2) #t) 'attempts) 0)
(check-equal? (dict-ref (incubate (hasheq 'stage 'incubation)) 'stage) 'illumination)
(check-equal? (dict-ref (incubate (hasheq 'stage 'illumination)) 'stage) 'verification)
(check-equal? (dict-ref (incubate (hasheq 'stage 'verification)) 'stage) 'preparation)

(displayln "sights.rkt: すべて確かめました")
