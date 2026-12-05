#lang racket/base
;; rhombus_eval の走り手。殻(shell/)が、Landlock の箱の中で、一度だけ動かす。
;;
;; 引数    … 本文のファイル(code.rhm)。前に `#lang rhombus` と、levels・tools・yes の import を足す。
;;            levels・tools・yes は raco make でコンパイル済みのものを読む。本文は、そのたびに展開して動かす。
;; stdout  … ホストとの管(hostio.rkt)。1 行に JSON 一つ: {"call": …} / {"yes": …} / 最後に {"end": …}
;; stdin   … ホストの返事だけ
;; 本文の println は別に集めて、{"end": {"out": …}} で返す。
;;   end: { phase: "compile"(読む・展開で止まった。何も動いていない)| "run"(走っていて失敗)| "done",
;;          out, error?, compile_ms, run_ms? }

(require racket/port json racket/runtime-path "hostio.rkt")

(define-runtime-path levels "levels.rhm")
(define-runtime-path tools "tools.rhm")
(define-runtime-path yes "yes.rhm")
(define-runtime-path hostio "hostio.rkt")

(define prelude
  (format "#lang rhombus\nimport: file(~s) open\n        file(~s) open\n        file(~s) open\n"
          (path->string levels) (path->string tools) (path->string yes)))
(define prelude-lines 4)
(define source-name "code.rhm")

(define (now) (current-inexact-monotonic-milliseconds))
(define (ms a b) (inexact->exact (round (- b a))))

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

(define pipe (current-output-port))
(define collected (open-output-string))

(define (finish! end)
  (write-json (hasheq 'end (hash-set end 'out (get-output-string collected))) pipe)
  (newline pipe)
  (flush-output pipe)
  (exit 0))

(define code
  (call-with-input-file (vector-ref (current-command-line-arguments) 0) port->string))

;; 本文の名前空間にも、この hostio をそのまま渡す(別に読みなおすと、管の口が空のものになる)。
(define ns (make-base-namespace))
(namespace-attach-module (variable-reference->namespace (#%variable-reference)) hostio ns)

(parameterize ([current-namespace ns]
               [read-accept-reader #t]
               [read-accept-lang #t]
               [host-out pipe]
               [current-output-port collected])
  (define t0 (now))
  (define compiled
    (with-handlers ([(lambda (_) #t)
                     (lambda (e) (finish! (hasheq 'phase "compile" 'error (message-of e) 'compile_ms (ms t0 (now)))))])
      (define in (open-input-string (string-append prelude code)))
      (port-count-lines! in)
      (compile (read-syntax source-name in))))
  (define t1 (now))
  (with-handlers ([(lambda (_) #t)
                   (lambda (e) (finish! (hasheq 'phase "run" 'error (message-of e) 'compile_ms (ms t0 t1) 'run_ms (ms t1 (now)))))])
    (parameterize ([current-module-declare-name (make-resolved-module-path 'loka-code)])
      (eval compiled))
    (define runtime '(submod 'loka-code configure-runtime))
    (when (module-declared? runtime) (dynamic-require runtime #f))
    (dynamic-require ''loka-code #f))
  (finish! (hasheq 'phase "done" 'compile_ms (ms t0 t1) 'run_ms (ms t1 (now)))))
