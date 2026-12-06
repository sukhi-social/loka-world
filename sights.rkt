;; ふたつの目の、Racket のかたち。docs/two-sights.md と lean/Loka/TwoSights.lean の写し。
;; 確かめ: racket sights-test.rkt
#lang racket/base

(require racket/list racket/string racket/match racket/dict)

(provide best-at-either-end
         names-next-call with-next-call suggest-call
         wait-cost how-to-wait peek-max-ms max-attempts
         incubate stage? all-stages)

;; ── 位置 ───────────────────────────────────────────────────────────────

;; 長い列は、両端だけを届ける。省いたぶんは、数えと次の一手で伝える。
(define (best-at-either-end items
                            #:head [head 3]
                            #:tail [tail 3]
                            #:next [next #f])
  (define n (length items))
  (if (<= n (+ head tail))
      (values items 0 #f)
      (let* ([front (take items head)]
             [back (take-right items tail)]
             [omitted (- n head tail)]
             [hint (or next (format "残り ~a 件。範囲を狭めて、もう一度" omitted))])
        (values (append front back) omitted hint))))

;; ── 断り方 ─────────────────────────────────────────────────────────────

(define next-call-words
  '("args.do" "do:" "やりなおす" "やり直し" "もう一度" "次は" "選ぶ" "呼ぶ" "accept"))

;; 断り文が、次の一手を名指しているか。
(define (names-next-call text)
  (ormap (λ (w) (string-contains? text w)) next-call-words))

(define (suggest-call tool [verb #f])
  (if verb
      (format "{ tool: \"~a\", args: { do: \"~a\" } }" tool verb)
      (format "{ tool: \"~a\" }" tool)))

;; 名指していなければ、足す。既存の文は、消さない。
(define (with-next-call text tool [verb #f])
  (if (names-next-call text)
      text
      (string-append text "\n次は: " (suggest-call tool verb) " でもう一度(直したうえで)")))

;; ── 待ち方 ─────────────────────────────────────────────────────────────

(define peek-max-ms 150000) ; loka-pace:wait は 150 秒まで

(define (wait-cost peeks [cost-per-peek 1]) (* peeks cost-per-peek))

;; 150 秒を超える待ちは、覗かずに、時計に預ける。預けた待ちの費用は零。
(define (how-to-wait ms)
  (if (<= ms peek-max-ms)
      (values 'peek (format "短い待ち(~a秒)。run_flow の wait で、その場で" (quotient ms 1000)))
      (values 'entrust
              (format "長い待ち(~a秒)。watch に預けて、離れる。待っているあいだは、新しいことを始めない"
                      (quotient ms 1000)))))

;; ── 熟考と、ひらめき(Wallas の四段)─────────────────────────────────

(define all-stages '(preparation incubation illumination verification))
(define (stage? s) (and (memq s all-stages) #t))

(define max-attempts 3) ; 同じ問いでの、試みの目安(2505.17813)

;; 進み(progressed)が無ければ数え、MAX_ATTEMPTS を過ぎたら、置く。
(define (incubate state [progressed #f])
  (define stage (dict-ref state 'stage 'preparation))
  (define attempts (dict-ref state 'attempts 0))
  (define next (if progressed 0 (add1 attempts)))
  (match stage
    ['preparation
     (if (> next max-attempts)
         (hasheq 'stage 'incubation 'attempts 0
                 'advice "置く。休むか、まったく別のことをする(散歩でも)。浮かんだら、検算してから戻る")
         (hasheq 'stage stage 'attempts next 'advice #f))]
    ['incubation
     (hasheq 'stage 'illumination 'attempts 0 'advice "浮かんだものを、まず書き取る。検算は、その次")]
    ['illumination
     (hasheq 'stage 'verification 'attempts 0 'advice "検算する。証拠と、確かめたことを、机に置く")]
    ['verification
     (hasheq 'stage 'preparation 'attempts 0 'advice "確かめたものを、書庫へ。次の問いへ")]
    [_ (hasheq 'stage stage 'attempts next 'advice #f)]))
