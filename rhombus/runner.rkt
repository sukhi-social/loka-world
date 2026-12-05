#lang racket/base
;; run_rhombus の走り手。hako の箱(Landlock / sandbox-exec)の中で、一度だけ動く。
;;
;; stdin  … Rhombus のコード(本文だけ)。前に `#lang rhombus` と、登録済みの loka.rhm の import を足す。
;;          loka.rhm は raco make でコンパイル済みのものを読む。本文は、そのたびに展開して動かす。
;; stdout / stderr … コードが書いたもの。失敗の知らせは stderr へ(行番号は本文の行に直してある)。
;; exit   … 0 走り終えた / 1 走っているあいだに失敗 / 2 読む・展開する段で止まった(何も動いていない)
;; $TMPDIR/.rhombus-meta.json … 段と時間。hako が読む(tmp/ は反映されない)。

(require racket/port json racket/runtime-path)

(define-runtime-path lib "loka.rhm")

(define prelude (format "#lang rhombus\nimport: file(~s)\n" (path->string lib)))
(define prelude-lines 2)
(define source-name "code.rhm")

(define (now) (current-inexact-monotonic-milliseconds))
(define (ms a b) (inexact->exact (round (- b a))))

;; 前に足した二行のぶん、行番号を戻す。
(define (fix-lines s)
  (regexp-replace* #rx"code\\.rhm:([0-9]+):" s
                   (lambda (_all line)
                     (format "code.rhm:~a:" (max 1 (- (string->number line) prelude-lines))))))

(define (message-of e)
  (fix-lines
   (with-output-to-string
     (lambda ()
       (parameterize ([current-error-port (current-output-port)]
                      [error-print-context-length 0])
         ((error-display-handler) (if (exn? e) (exn-message e) (format "~a" e)) e))))))

(define meta (make-hasheq))
(define (save-meta!)
  (define dir (getenv "TMPDIR"))
  (when dir
    (with-output-to-file (build-path dir ".rhombus-meta.json")
      (lambda () (write-json meta))
      #:exists 'replace)))

(define (stop! phase code e)
  (flush-output (current-output-port))
  (hash-set! meta 'phase (symbol->string phase))
  (hash-set! meta 'error (message-of e))
  (save-meta!)
  (write-string (hash-ref meta 'error) (current-error-port))
  (exit code))

(define code (port->string (current-input-port)))
(define ns (make-base-namespace))

(parameterize ([current-namespace ns]
               [read-accept-reader #t]
               [read-accept-lang #t])
  ;; 読む・展開する。ここで止まれば、本文は一行も動いていない。
  (define t0 (now))
  (define compiled
    (with-handlers ([(lambda (_) #t) (lambda (e) (hash-set! meta 'compile_ms (ms t0 (now))) (stop! 'compile 2 e))])
      (define in (open-input-string (string-append prelude code)))
      (port-count-lines! in)
      (compile (read-syntax source-name in))))
  (define t1 (now))
  (hash-set! meta 'compile_ms (ms t0 t1))

  ;; 動かす。
  (with-handlers ([(lambda (_) #t) (lambda (e) (hash-set! meta 'run_ms (ms t1 (now))) (stop! 'run 1 e))])
    (parameterize ([current-module-declare-name (make-resolved-module-path 'loka-code)])
      (eval compiled))
    (define runtime '(submod 'loka-code configure-runtime))
    (when (module-declared? runtime) (dynamic-require runtime #f))
    (dynamic-require ''loka-code #f))
  (flush-output (current-output-port))
  (hash-set! meta 'run_ms (ms t1 (now)))
  (hash-set! meta 'phase "done")
  (save-meta!))
