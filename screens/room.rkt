#lang racket/base
;; 部屋と状態は ruby(room.rb / state.rb)が持つ。ここは、その声を聞く細い橋(room.mjs・state.mjs と同じ)。
;; どの ruby スクリプトも JSON を一つ返す。失敗は {"error": "..."}。失敗は exn:fail:user で投げる。
;;
;; 置き場所(paths.mjs と同じ):
;;   WORLD_DATA(既定 ~/.shiro/world) / ROOM_ROOT(<DATA>/room) / WORLD_STATE(<DATA>/state)

(require json racket/port racket/runtime-path racket/string racket/file)

(provide room state-of state-dir passphrase owner-account
         read-json-file write-private-json!)

(define-runtime-path loka-root "..")

(define owner-account "kuro43_")

(define (env name) (let ([v (getenv name)]) (and v (not (string=? v "")) v)))

(define data-dir
  (or (env "WORLD_DATA") (path->string (build-path (find-system-path 'home-dir) ".shiro" "world"))))
(define room-root (or (env "ROOM_ROOT") (path->string (build-path data-dir "room"))))
(define state-dir (or (env "WORLD_STATE") (path->string (build-path data-dir "state"))))

;; 合鍵(auth.mjs と同じ順)。作るのは殻(shell/)。ここは読むだけ。
(define (passphrase)
  (or (env "WORLD_PASSPHRASE")
      (env "WORLD_TOKEN")
      (let ([f (build-path state-dir "passphrase")])
        (and (file-exists? f)
             (let ([k (string-trim (file->string f))]) (and (not (string=? k "")) k))))))

(define ruby (or (find-executable-path "ruby") "/usr/bin/ruby"))

(define (run-ruby script args extra-env)
  (define file (build-path loka-root "ruby" script))
  (define vars (environment-variables-copy (current-environment-variables)))
  (for ([kv (list* (cons "ROOM_ROOT" room-root) (cons "WORLD_STATE" state-dir) extra-env)])
    (environment-variables-set! vars (string->bytes/utf-8 (car kv)) (string->bytes/utf-8 (cdr kv))))
  (define-values (sp out in err)
    (parameterize ([current-environment-variables vars])
      (apply subprocess #f #f #f ruby (path->string file) args)))
  (close-output-port in)
  (define err-box (box ""))
  (define err-th (thread (λ () (set-box! err-box (port->string err)))))
  (define text (port->string out))
  (subprocess-wait sp)
  (thread-wait err-th)
  (define err-text (unbox err-box))
  (close-input-port out)
  (close-input-port err)
  (define parsed (with-handlers ([exn:fail? (λ (_) 'unreadable)]) (string->jsexpr text)))
  (cond
    [(eq? parsed 'unreadable)
     (raise-user-error (format "~a の返しが読み取れません(exit ~a): ~a" script (subprocess-status sp) text))]
    [(and (hash? parsed) (hash-ref parsed 'error #f)) => (λ (e) (raise-user-error (format "~a" e)))]
    [(not (zero? (subprocess-status sp))) (raise-user-error (format "~a が exit ~a ~a" script (subprocess-status sp) err-text))]
    [else parsed]))

;; 部屋(アカウントごと)。
(define (room account . args)
  (run-ruby "room.rb" args
            (list (cons "WORLD_ACCOUNT" account)
                  (cons "WORLD_REGISTRY" (path->string (build-path state-dir "registry.json"))))))

;; 集中・タスク(state/users/<account>/ の下だけ)。
(define (state-of account . args)
  (run-ruby "state.rb" args
            (list (cons "WORLD_ACCOUNT" account)
                  (cons "WORLD_STATE" (path->string (build-path state-dir "users" account)))
                  (cons "TZ" (or (env "WORLD_TIMEZONE") "Asia/Seoul")))))

(define (read-json-file p)
  (with-handlers ([exn:fail? (λ (_) #f)])
    (call-with-input-file p read-json)))

;; 書きかけを見せないよう、隣に書いてから名前を変える。持ち主だけが読める。
(define (write-private-json! p value)
  (make-directory* (let-values ([(dir _n _d) (split-path p)]) dir))
  (define tmp (format "~a.~a.tmp" p (getpid)))
  (with-output-to-file tmp #:exists 'truncate
    (λ () (write-json value) (newline)))
  (file-or-directory-permissions tmp #o600)
  (rename-file-or-directory tmp p #t))

(require (only-in racket/os getpid))
