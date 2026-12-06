#lang racket/base
;; 人間の窓口の画面(portal.mjs を移したもの)。Racket の web-server で、殻(shell/)の裏に立つ。
;;
;; 見せるもの : shared_drive(一手間の向こう側)、diary/public、公開ページ、登録の手引き。
;; 見せないもの: diary/private、.trash、.log。
;; 「踏み込み」: 机・書庫・成果は、理由を添えてはじめて開く(/peek)。やったことは .log に残る(room.rb)。
;;
;; 入口(合鍵・Google・sukhi)と cookie の確かめは殻が持つ。殻は、127.0.0.1 から合鍵つきで来て、
;; 入った人なら x-loka-account を添える。ここはそれだけを信じる(cookie は見ない)。
;; HTML は x-expression で組む。差し込む値は、組むときに必ずエスケープされる。
;;
;;   racket screens/main.rkt     WORLD_SCREENS_PORT(8792) で待つ

(require racket/string racket/list racket/port racket/system racket/runtime-path
         json net/url net/uri-codec xml file/sha1
         web-server/servlet-env web-server/http
         (only-in net/base64 base64-decode)
         "room.rkt")

(define-runtime-path loka-root "..")

(define (env name) (let ([v (getenv name)]) (and v (not (string=? v "")) v)))

;; ── 決まり ───────────────────────────────────────────────────────────

(define date-rx #px"^\\d{4}-\\d{2}-\\d{2}$")
(define peekable '("desk" "library" "achievements"))
(define public-slug-rx #px"^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$")
(define public-account-rx #px"^(?:[A-Za-z0-9_.-]{1,64}|[A-Za-z0-9_.+-]{1,64}@floorp\\.app)$")
(define (public-pages-file) (build-path state-dir "public-pages.json"))
(define (settings-file) (build-path state-dir "settings.json"))

(define google-client-id (env "WORLD_GOOGLE_CLIENT_ID"))
(define google-domain
  (string-downcase (regexp-replace #rx"^@" (or (env "WORLD_GOOGLE_DOMAIN") "floorp.app") "")))

;; 窓口から来た道を、.. や絶対の道なしの、まっすぐな相対の道に直す。通せないときは #f。
(define (safe-rel s)
  (define parts (filter (λ (p) (not (string=? p ""))) (string-split (or s "") "/" #:trim? #f)))
  (and (pair? parts)
       (not (ormap (λ (p) (or (member p '("." "..")) (string-contains? p "\0"))) parts))
       (string-join parts "/")))

(define (enc s) (uri-encode s))
(define (enc-path rel) (string-join (map uri-encode (string-split rel "/")) "/"))
(define (raw-href rel) (string-append "/raw/" (enc-path rel)))
(define (peek-href path reason)
  (string-append "/peek?path=" (enc path) (if (and reason (not (string=? reason ""))) (string-append "&reason=" (enc reason)) "")))

(define (fmt-size n)
  (cond [(< n 1024) (format "~a B" n)]
        [(< n (* 1024 1024)) (format "~a KB" (real->decimal-string (/ n 1024.0) 1))]
        [else (format "~a MB" (real->decimal-string (/ n 1024.0 1024.0) 1))]))

(define (html-name? name) (regexp-match? #rx"(?i:\\.html?)$" name))

;; ── ページ ───────────────────────────────────────────────────────────

(define style #<<CSS
  :root { color-scheme: light; }
  body { font: 16px/1.7 system-ui, sans-serif; max-width: 40rem; margin: 3rem auto;
         padding: 0 1rem 4rem; color: #4a3f37; background: #fbf6ee; }
  h1 { font-weight: normal; font-size: 1.2rem; letter-spacing: .02em; }
  h2 { font-weight: normal; font-size: 1rem; color: #8a7c6d; margin-top: 2rem; }
  a { color: #9a5b3f; }
  ul { padding-left: 1.2rem; }
  li { margin: .2rem 0; }
  pre { background: #fff; border: 1px solid #eee3d5; border-radius: 8px; padding: .8rem;
        overflow-x: auto; white-space: pre-wrap; word-break: break-word; }
  code { background: #fff; border: 1px solid #eee3d5; border-radius: 4px; padding: .1rem .3rem; }
  form { margin: .6rem 0; }
  input[type=password], input[type=text] { font: inherit; padding: .4rem .5rem;
        border: 1px solid #e0d4c4; border-radius: 6px; background: #fff; width: 100%; box-sizing: border-box; }
  button { font: inherit; padding: .4rem .9rem; border: 1px solid #e0d4c4; border-radius: 6px;
        background: #fff; color: #4a3f37; cursor: pointer; }
  .muted { color: #a99a89; font-size: .88rem; }
  .card { background: #fff; border: 1px solid #eee3d5; border-radius: 10px; padding: 1rem 1.2rem; margin: 1rem 0; }
CSS
  )

(define (html-response code text #:headers [headers '()])
  (response/full code #f (current-seconds) #"text/html; charset=utf-8" headers (list (string->bytes/utf-8 text))))

(define (page title body #:code [code 200])
  (html-response
   code
   (string-append
    "<!doctype html><meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\n"
    (xexpr->string `(title ,(string-append title " · world")))
    "<style>" style "</style>\n<body>"
    (xexpr->string `(h1 ,title))
    (apply string-append (map xexpr->string body)))))

(define back-home '(p (a ((href "/")) "窓口へ戻る")))
(define (muted . xs) `(p ((class "muted")) ,@xs))
(define (card . xs) `(div ((class "card")) ,@xs))

(define (redirect-to where #:code [code 302])
  (response/full code #f (current-seconds) #f (list (header #"Location" (string->bytes/utf-8 where))) '()))

(define (plain code text)
  (response/full code #f (current-seconds) #"text/plain; charset=utf-8" '() (list (string->bytes/utf-8 text))))

(define (bytes-response mime bs #:headers [headers '()])
  (response/full 200 #f (current-seconds) (string->bytes/utf-8 mime)
                 (cons (header #"Cache-Control" #"no-store") headers) (list bs)))

(define (err-message e) (if (exn? e) (exn-message e) (format "~a" e)))

;; ── 公開ページ ───────────────────────────────────────────────────────

(define (public-sites)
  (define data (read-json-file (public-pages-file)))
  (define sites (and (hash? data) (hash-ref data 'sites #f)))
  (if (hash? sites)
      (for/hash ([(k site) (in-hash sites)]
                 #:when (let ([slug (symbol->string k)])
                          (and (regexp-match? public-slug-rx slug)
                               (hash? site)
                               (string? (hash-ref site 'account #f))
                               (regexp-match? public-account-rx (hash-ref site 'account))
                               (equal? (hash-ref site 'folder #f) slug))))
        (values (symbol->string k) site))
      (hash)))

(define (save-public-sites! sites)
  (write-private-json! (public-pages-file)
                       (hasheq 'sites (for/hasheq ([(k v) (in-hash sites)]) (values (string->symbol k) v)))))

(define (public-index-page)
  (define slugs (sort (hash-keys (public-sites)) string<?))
  (page "公開ページ"
        (list (muted "loka から公開されているページです。")
              (card (if (null? slugs)
                        (muted "まだ公開されたページはありません。")
                        `(ul ,@(for/list ([s slugs]) `(li (a ((href ,(string-append "/open/" (enc s) "/"))) ,s)))))))))

(define (publication-page account saved [message ""])
  (define sites (public-sites))
  (define tree (with-handlers ([exn:fail? (λ (_) (hasheq 'tree '()))])
                 (room account "tree" "--path" "shared_drive" "--depth" "2")))
  (define candidates
    (for/list ([node (hash-ref tree 'tree '())]
               #:when (and (equal? (hash-ref node 'type #f) "dir")
                           (regexp-match? public-slug-rx (hash-ref node 'name ""))
                           (for/or ([c (hash-ref node 'children '())])
                             (and (equal? (hash-ref c 'type #f) "file") (equal? (hash-ref c 'name #f) "index.html")))))
      (hash-ref node 'name)))
  (define visible
    (sort (for/list ([(slug site) (in-hash sites)]
                     #:when (or (equal? (hash-ref site 'account) account) (equal? account owner-account)))
            (cons slug site))
          string<? #:key car))
  (define notice
    (cond [(not (string=? message "")) message]
          [(equal? saved "published") "公開しました。"]
          [(equal? saved "unpublished") "公開をやめました。"]
          [else ""]))
  (page "公開ページの管理"
        (list
         (card '(p "shared_drive 内のフォルダーを、公開ページとして一覧と個別 URL に載せます。")
               (muted "公開すると、そのフォルダー内のすべてのファイルが誰でも見られます。index.html が入口です。")
               (if (string=? notice "") "" (muted notice))
               `(form ((method "post") (action "/publish"))
                      (input ((type "hidden") (name "action") (value "publish")))
                      ,(if (null? candidates)
                           (muted "shared_drive 内に index.html を持つフォルダーがあると、ここから公開できます。")
                           `(select ((name "folder") (required "required"))
                                    (option ((value "")) "公開するフォルダー")
                                    ,@(for/list ([f candidates]) `(option ((value ,f)) ,f))))
                      (p (button ((type "submit") ,@(if (null? candidates) '((disabled "disabled")) '())) "公開する"))))
         '(h2 "公開中")
         (card (if (null? visible)
                   (muted "公開中のページはありません。")
                   `(ul ,@(for/list ([pair visible])
                            (define slug (car pair))
                            `(li (a ((href ,(string-append "/open/" (enc slug) "/"))) ,slug) " "
                                 (span ((class "muted")) ,(hash-ref (cdr pair) 'account))
                                 (form ((method "post") (action "/publish"))
                                       (input ((type "hidden") (name "action") (value "unpublish")))
                                       (input ((type "hidden") (name "folder") (value ,slug)))
                                       (button ((type "submit")) "公開をやめる")))))))
         '(p (a ((href "/open")) "公開ページ一覧を見る"))
         back-home)))

(define file-marker-rx #px"<!--\\s*loka:bundle\\s+([A-Za-z0-9][A-Za-z0-9_.-]{0,127})\\s*-->")
(define glob-marker-rx
  #px"<!--\\s*loka:bundle-glob\\s+([A-Za-z0-9_-]{1,64})/([A-Za-z0-9_-]{1,32})\\*\\.md\\s+as\\s+([A-Za-z0-9_-]{1,64})\\s*-->")

;; 印: (list start end id kind args)
(define (bundle-markers html)
  (define (found rx make)
    (for/list ([m (regexp-match-positions* rx html #:match-select values)])
      (define (g i) (substring html (car (list-ref m i)) (cdr (list-ref m i))))
      (make (car (car m)) (cdr (car m)) g)))
  (define markers
    (sort (append (found file-marker-rx (λ (s e g) (list s e (string-append "loka-bundle-" (g 1)) 'file (list (g 1)))))
                  (found glob-marker-rx (λ (s e g) (list s e (string-append "loka-bundle-" (g 3)) 'glob (list (g 1) (g 2))))))
          < #:key car))
  (when (or (> (length markers) 4) (check-duplicates (map caddr markers)))
    (error "公開データの指定が多すぎます"))
  markers)

(define (bundled-script marker site total)
  (define folder (hash-ref site 'folder))
  (define account (hash-ref site 'account))
  (define value
    (case (list-ref marker 3)
      [(file)
       (define r (room account "serve" "--path" (format "shared_drive/~a/~a" folder (car (list-ref marker 4)))))
       (unless (string-prefix? (hash-ref r 'mime "") "text/") (error "公開データはテキストだけ使えます"))
       (define bs (base64-decode (string->bytes/utf-8 (hash-ref r 'base64 ""))))
       (set-box! total (+ (unbox total) (bytes-length bs)))
       (bytes->string/utf-8 bs #\uFFFD)]
      [(glob)
       (define args (list-ref marker 4))
       (define r (room account "bundle-markdown" "--path" (format "shared_drive/~a/~a" folder (first args)) "--prefix" (second args)))
       (define contents (for/list ([f (hash-ref r 'files '())]) (hash-ref f 'content "")))
       (set-box! total (+ (unbox total) (for/sum ([c contents]) (bytes-length (string->bytes/utf-8 c)))))
       contents]))
  (when (> (unbox total) (* 1024 1024)) (error "公開データの合計が大きすぎます"))
  (format "<script type=\"application/json\" id=\"~a\">~a</script>"
          (list-ref marker 2) (string-replace (jsexpr->string value) "<" "\\u003c")))

(define (bundled-html html markers site)
  (define total (box 0))
  (define out (open-output-string))
  (define cursor
    (for/fold ([cursor 0]) ([m markers])
      (write-string (substring html cursor (car m)) out)
      (write-string (with-handlers ([exn:fail? (λ (e)
                                                 (eprintf "loka public bundle failed (~a): ~a\n" (hash-ref site 'folder) (err-message e))
                                                 (substring html (car m) (cadr m)))])
                      (bundled-script m site total))
                    out)
      (cadr m)))
  (write-string (substring html cursor) out)
  (get-output-string out))

(define public-headers
  (list (header #"X-Content-Type-Options" #"nosniff")
        (header #"Access-Control-Allow-Origin" #"*")
        (header #"Cross-Origin-Resource-Policy" #"cross-origin")
        (header #"Referrer-Policy" #"no-referrer")))

(define (serve-public segs)
  ;; segs は "open" のあと。末尾の "" は、末尾の / を表す。
  (define trailing? (and (pair? segs) (equal? (last segs) "")))
  (define parts (if trailing? (drop-right segs 1) segs))
  (cond
    [(null? parts) (public-index-page)]
    [(ormap (λ (p) (or (not (string? p)) (string-contains? p "/") (string-contains? p "\\") (string-contains? p "\0"))) parts)
     (page "その道は通らない" (list back-home) #:code 400)]
    [else
     (define slug (car parts))
     (define site (hash-ref (public-sites) slug #f))
     (define asset-parts (if (or (null? (cdr parts)) trailing?) (append (cdr parts) '("index.html")) (cdr parts)))
     (define asset (safe-rel (string-join asset-parts "/")))
     (cond
       [(not site) (page "公開ページがありません" (list back-home) #:code 404)]
       [(not asset) (page "その道は通らない" (list back-home) #:code 400)]
       [else
        (with-handlers ([exn:fail? (λ (_) (page "公開ページがありません" (list back-home) #:code 404))])
          (define r (room (hash-ref site 'account) "serve" "--path" (format "shared_drive/~a/~a" (hash-ref site 'folder) asset)))
          (define bs (base64-decode (string->bytes/utf-8 (hash-ref r 'base64 ""))))
          (define mime (hash-ref r 'mime "application/octet-stream"))
          (define html? (string-prefix? mime "text/html"))
          (define headers
            (if html?
                (cons (header #"Content-Security-Policy" #"sandbox allow-scripts allow-top-navigation-by-user-activation") public-headers)
                public-headers))
          (define text (and (equal? asset "index.html") html? (bytes->string/utf-8 bs #\uFFFD)))
          (define markers (if text (bundle-markers text) '()))
          (if (pair? markers)
              (bytes-response mime (string->bytes/utf-8 (bundled-html text markers site)) #:headers headers)
              (bytes-response mime bs #:headers headers)))])]))

;; ── 入口・ホーム ─────────────────────────────────────────────────────

(define login-messages
  (hash "badkey" "合鍵が違うようです。"
        "google-off" "Google ログインは設定されていません。"
        "google-csrf" "Google ログインを確認できませんでした。もう一度お試しください。"
        "google" "Google ログインを確認できませんでした。"))

(define (login-page message origin)
  (page "シロの部屋"
        (list
         (card '(p "ここは、シロの部屋の窓口です。")
               (if message (muted message) "")
               (if google-client-id
                   `(div (p ((class "muted")) ,(format "@~a の Google アカウントで入れます。" google-domain))
                         (div ((id "g_id_onload") (data-client_id ,google-client-id)
                               (data-login_uri ,(string-append origin "/enter/google")) (data-auto_prompt "false")) "")
                         (div ((class "g_id_signin") (data-type "standard") (data-size "large") (data-theme "outline")
                               (data-text "signin_with") (data-shape "rectangular")) "")
                         (script ((src "https://accounts.google.com/gsi/client") (async "async") (defer "defer")) ""))
                   "")
               '(form ((method "post") (action "/enter"))
                      (input ((type "password") (name "passphrase") (placeholder "合鍵") (autocomplete "current-password") (autofocus "autofocus")))
                      (p (button ((type "submit")) "入る")))
               '(p ((class "muted")) "または " (a ((href "/oauth/sukhi/login")) "sukhi アカウントでログイン")
                   " すると、この部屋に入って、AI に渡す鍵も取れます。")))))

(define (entries-html entries base-href #:raw-base [raw-base #f])
  (cond
    [(or (not entries) (null? entries)) (muted "まだ何もありません。")]
    [else
     (define items
       (for/list ([e entries] #:when (equal? (hash-ref e 'type #f) "file"))
         (define name (hash-ref e 'name))
         (define html? (and raw-base (html-name? name)))
         (define href (cond [html? (string-append raw-base (enc name))]
                            [base-href (string-append base-href (enc name))]
                            [else #f]))
         (define label (if html? (string-append name " ↗") name))
         `(li ,(if href `(a ((href ,href)) ,label) label) " " (span ((class "muted")) ,(fmt-size (hash-ref e 'size 0))))))
     (if (null? items) (muted "ファイルはありません。") `(ul ,@items))]))

(define (origin-of req)
  (define (h name)
    (define v (headers-assq* name (request-headers/raw req)))
    (and v (string-trim (car (string-split (bytes->string/utf-8 (header-value v) #\?) "," #:trim? #f)))))
  (or (let ([o (env "WORLD_PUBLIC_ORIGIN")]) (and o (regexp-replace #rx"/+$" o "")))
      (format "~a://~a" (if (equal? (h #"x-forwarded-proto") "https") "https" "http")
              (or (h #"x-forwarded-host") (h #"host") "localhost"))))

(define (home-page req account)
  (define (try thunk fallback) (with-handlers ([exn:fail? fallback]) (thunk)))
  (define shared (try (λ () (room account "shared")) (λ (e) (hasheq 'entries '() 'error (err-message e)))))
  (define diary (try (λ () (room account "diary-list" "--visibility" "public")) (λ (_) '())))
  (define focus (try (λ () (state-of account "focus")) (λ (_) (hasheq 'focusing #f))))
  (define teams (try (λ () (room account "team-list")) (λ (_) (hasheq 'teams '()))))
  (define focus-text
    (if (eq? (hash-ref focus 'focusing #f) #f)
        "いまは、扉が開いている。"
        (format "いまは集中中~a~a。"
                (let ([t (hash-ref focus 'task #f)]) (if (and t (not (equal? t ""))) (format ": ~a" t) ""))
                (let ([m (hash-ref focus 'minutes #f)]) (if (and m (not (equal? m 0))) (format "(~a分のつもり)" m) "")))))
  (define team-list (hash-ref teams 'teams '()))
  (page "シロの部屋"
        (list
         (muted "ここは、シロの部屋の窓口です。共有された物と、公開の日記だけが見えます。")
         (card `(p ,focus-text))
         '(h2 "チーム")
         (card (if (null? team-list)
                   (muted "まだチームはありません。")
                   `(ul ,@(for/list ([t team-list])
                            (define ref (or (hash-ref t 'id #f) (hash-ref t 'name "")))
                            `(li (a ((href ,(string-append "/team/" (enc ref)))) ,(hash-ref t 'name ""))
                                 (span ((class "muted"))
                                       ,(format " · ~a 人~a" (length (hash-ref t 'members '()))
                                                (if (equal? (hash-ref t 'owner #f) account) " · 持ち主" "")))))))
               '(form ((method "post") (action "/teams"))
                      (p ((class "muted")) "チームは、みんなで見る共有の部屋です。作った人が持ち主になります。")
                      (input ((type "text") (name "name") (placeholder "新しいチームの名前")))
                      (p (button ((type "submit")) "作る"))))
         '(h2 "共有ドライブ")
         (card (entries-html (hash-ref shared 'entries '()) "/shared/" #:raw-base "/raw/shared_drive/")
               (let ([e (hash-ref shared 'error #f)]) (if e (muted (format "(読めませんでした: ~a)" e)) "")))
         '(p (a ((href "/publish")) "公開ページを管理する"))
         '(h2 "公開の日記")
         (card (if (null? diary)
                   (muted "まだ公開の日記はありません。")
                   `(ul ,@(for/list ([d diary])
                            `(li (a ((href ,(string-append "/diary/public/" (enc (hash-ref d 'date ""))))) ,(hash-ref d 'date ""))
                                 (span ((class "muted")) ,(let ([m (hash-ref d 'mood #f)]) (if (and m (not (equal? m ""))) (format " · ~a" m) ""))))))))
         '(h2 "共有 HTML からデータを読む")
         (card (muted "共有ドライブの HTML は、同じフォルダのファイルを相対パスで読めます。助手を使うと、すこし楽です。")
               '(pre "<script src=\"/loka.js\"></script>\n<script>\n  const data = await loka.json(\"data.json\");\n</script>"))
         '(h2 "AI から繋ぐ")
         (card `(p "MCP の endpoint は " (code ,(string-append (origin-of req) "/mcp")) "。" (br)
                   "Web の AI からは、URL を入れて、この合鍵で認可します。"))
         '(h2 "踏み込む")
         (card '(form ((method "post") (action "/peek"))
                      (p ((class "muted")) "机・書庫・成果は、理由を添えてはじめて開きます。開いた先は、一覧からファイルをたどって読めます。開いたことは記録されます。")
                      (input ((type "text") (name "path") (placeholder "desk / library / achievements") (value "desk")))
                      (p (input ((type "text") (name "reason") (placeholder "なぜ見るのか、ひとこと"))))
                      (p (button ((type "submit")) "踏み込む"))))
         '(p (a ((href "/settings")) "設定(確認なしにする道具)"))
         '(form ((method "post") (action "/leave")) (p (button ((type "submit")) "出る"))))))

;; ── 設定 ─────────────────────────────────────────────────────────────

;; 選べる道具と、その札。正本は tools.mjs。起きるときに一度だけ node に聞く。
(define choosable-tools
  (let* ([node (or (env "WORLD_NODE_BIN") (find-executable-path "node") (find-executable-path "node-24"))]
         [tools (path->string (simplify-path (build-path loka-root "node" "tools.mjs")))]
         [script (format "import { CHOOSABLE_TOOLS, toolLabel } from ~s; console.log(JSON.stringify(CHOOSABLE_TOOLS.map((n) => [n, toolLabel(n)])));"
                         (string-append "file://" tools))])
    (with-handlers ([exn:fail? (λ (e) (eprintf "screens: 道具の目録を読めなかった: ~a\n" (err-message e)) '())])
      (define out (with-output-to-string (λ () (system* node "--input-type=module" "-e" script))))
      (for/list ([pair (string->jsexpr out)]) (cons (first pair) (second pair))))))

(define (readonly-tools account)
  (define all (read-json-file (settings-file)))
  (define mine (and (hash? all) (hash-ref all (string->symbol account) #f)))
  (define list (and (hash? mine) (hash-ref mine 'readonly #f)))
  (if (list? list) list '()))

(define (set-readonly-tools! account chosen)
  (define all (let ([a (read-json-file (settings-file))]) (if (hash? a) a (hasheq))))
  (define key (string->symbol account))
  (define mine (let ([m (hash-ref all key #f)]) (if (hash? m) m (hasheq))))
  (write-private-json! (settings-file) (hash-set all key (hash-set mine 'readonly (remove-duplicates chosen)))))

;; 声(voice.mjs の loadVoice と同じ読みかた)。書くのは Node(/voice/*)。
(define (safe-name account)
  (regexp-replace #rx"^\\.+" (regexp-replace* #rx"[^a-z0-9._-]" (string-downcase account) "_") "_"))

(define (load-voice account)
  (or (read-json-file (build-path state-dir "voices" (safe-name account) "voice.json"))
      (and (equal? account owner-account) (env "MASTODON_API_BASE_URL") (env "MASTODON_ACCESS_TOKEN")
           (hasheq 'connectedAt "env"))))

(define (voice-section account note)
  (define v (load-voice account))
  (define notes (hash "connected" "声を繋ぎました。" "dropped" "声を外しました。" "watch" "聴く相手を変えました。"))
  (define env? (and v (equal? (hash-ref v 'connectedAt #f) "env")))
  (card '(h2 "声(sukhi)")
        (let ([n (and note (hash-ref notes note #f))]) (if n (muted n) ""))
        (cond
          [(not v) (muted "まだ繋がっていません。ボットのアカウントで sukhi にログインすると、その声で話せます。")]
          [env? '(p "サーバーの設定の声(持ち主)で繋がっています。")]
          [else
           `(div (p ,(format "@~a の声で繋がっています。" (or (hash-ref v 'acct #f) "?"))
                    (span ((class "muted")) ,(format "(~a~a)" (hash-ref v 'connectedAt "") (if (equal? (hash-ref v 'via #f) "token") "、token" ""))))
                 (form ((method "post") (action "/voice/watch"))
                       (p ((class "muted")) "聴いている相手(1 行に 1 つ。" (code "user") " か、別のサーバーの " (code "user@host")
                          ")。この人からの DM と、名前を呼ぶ投稿(公開でも)を拾います。")
                       (textarea ((name "watch") (rows "3") (cols "36")) ,(string-join (hash-ref v 'watch '()) "\n"))
                       (p (button ((type "submit")) "この人たちを聴く"))))])
        `(p (a ((href "/voice/connect")) ,(if (and v (not env?)) "別のボットで繋ぎなおす" "声を繋ぐ"))
            (span ((class "muted")) "(sukhi にボットのアカウントでログインします。投稿と DM の許可を頼みます)"))
        (if (and v (not env?))
            '(form ((method "post") (action "/voice/disconnect")) (p (button ((type "submit")) "声を外す")))
            "")
        '(details
          (summary ((class "muted")) "ログインの代わりに、token を貼って繋ぐ")
          (form ((method "post") (action "/voice/token"))
                (p ((class "muted")) "ボットの access token(read と write の許可つき)。確かめるだけで、画面には出しません。サーバーには、声の鍵として、このアカウントの部屋にだけしまいます。")
                (input ((type "password") (name "token") (autocomplete "off") (placeholder "access token")))
                (p (button ((type "submit")) "この token で繋ぐ"))))))

(define (settings-page account saved? voice-note)
  (define current (readonly-tools account))
  (page "設定"
        (list
         (card `(p (b ,account) " の設定。")
               (muted "印をつけた道具は「読み取り専用」と申告され、Gemini Enterprise などのユーザー確認が省かれます。readOnlyHint を尊重する他のクライアントでも、確認なしで走ります。既定は、正直なまま(印なし)。")
               (if saved? (muted "保存しました。") "")
               `(form ((method "post") (action "/settings"))
                      (ul ,@(if (null? choosable-tools)
                                (list '(li ((class "muted")) "選べる道具がありません。"))
                                (for/list ([t choosable-tools])
                                  `(li (label (input ((type "checkbox") (name "tool") (value ,(car t))
                                                      ,@(if (member (car t) current) '((checked "checked")) '())))
                                              " " ,(cdr t))))))
                      (p (button ((type "submit")) "保存する"))))
         (voice-section account voice-note)
         back-home)))

;; ── 踏み込む・チーム ─────────────────────────────────────────────────

(define (peek-page target reason account)
  (define up (let ([i (for/last ([c target] [k (in-naturals)] #:when (char=? c #\/)) k)]) (and i (substring target 0 i))))
  (define crumb
    (list (muted (format "~a · ~a" target (if (string=? reason "") "理由なし" reason)))
          (if (and up (member up peekable)) `(p (a ((href ,(peek-href up reason))) ,(string-append "↑ " up))) "")))
  (with-handlers ([exn:fail? (λ (e) (page "開けません" (append crumb (list `(p ,(err-message e)) back-home)) #:code 404))])
    (define r (room account "open" "--path" target "--reason" (if (string=? reason "") "理由なし" reason)))
    (define inner
      (cond
        [(hash-ref r 'entries #f)
         => (λ (entries)
              (if (null? entries)
                  (muted "空です。")
                  `(ul ,@(for/list ([e entries])
                           (define name (hash-ref e 'name))
                           (define href (peek-href (string-append target "/" name) reason))
                           (if (equal? (hash-ref e 'type #f) "dir")
                               `(li (a ((href ,href)) ,(string-append name "/")))
                               `(li (a ((href ,href)) ,name) " " (span ((class "muted")) ,(fmt-size (hash-ref e 'size 0)))))))))]
        [else
         `(div ,(card `(pre ,(hash-ref r 'content "")))
               ,(if (html-name? target)
                    `(p (a ((href ,(string-append (raw-href target) (if (string=? reason "") "" (string-append "?reason=" (enc reason))))))
                           "アプリとして開く ↗"))
                    ""))]))
    (page target (append crumb (list (card inner) back-home)))))

(define (team-page ref account saved?)
  (with-handlers ([exn:fail? (λ (e) (page "チームが無い" (list `(p ,(err-message e)) back-home) #:code 404))])
    (define data (room account "team-members" "--team" ref))
    (define files (room account "team-files" "--team" ref))
    (define id (or (hash-ref data 'id #f) ref))
    (define file-entries (filter (λ (e) (equal? (hash-ref e 'type #f) "file")) (hash-ref files 'entries '())))
    (page (hash-ref data 'team ref)
          (list
           (card (muted (format "~a — みんなで見る共有の部屋。" (hash-ref data 'team ref)))
                 (if saved? (muted "加えました。") "")
                 '(h3 "共有")
                 (if (null? file-entries)
                     (muted "まだ何もありません。AI が team_share で、ここへ移せます。")
                     `(ul ,@(for/list ([e file-entries])
                              (define name (hash-ref e 'name))
                              `(li (a ((href ,(format "/team/~a/raw/~a" (enc id) (enc name))))
                                      ,(if (html-name? name) (string-append name " ↗") name))
                                   " " (span ((class "muted")) ,(fmt-size (hash-ref e 'size 0)))))))
                 '(h3 "メンバー")
                 `(ul ,@(for/list ([m (hash-ref data 'members '())])
                          `(li ,m ,(if (equal? m (hash-ref data 'owner #f)) '(span ((class "muted")) " · 持ち主") ""))))
                 '(h3 "招く")
                 `(form ((method "post") (action ,(format "/team/~a/member" (enc id))))
                        (input ((type "text") (name "account") (placeholder "招く相手のアカウント名")))
                        (p (button ((type "submit")) "招く"))))
           back-home))))

;; ── loka.js ──────────────────────────────────────────────────────────

(define loka-js #<<JS
(function () {
  var base = null;
  try {
    var s = document.currentScript;
    if (s && s.dataset && s.dataset.base) base = new URL(s.dataset.base, location.href);
  } catch (e) {}
  function url(name) {
    return new URL(String(name), base || location.href);
  }
  function get(name, opt) {
    var u = url(name);
    return fetch(u, opt).then(function (r) {
      if (!r.ok) throw new Error("loka: " + r.status + " " + u.pathname);
      return r;
    });
  }
  function shared(name, opt) {
    var p = String(name).split("/").map(encodeURIComponent).join("/");
    return fetch("/raw/shared_drive/" + p, opt).then(function (r) {
      if (!r.ok) throw new Error("loka: " + r.status + " shared_drive/" + p);
      return r;
    });
  }
  window.loka = {
    get: get,
    text: function (n, o) { return get(n, o).then(function (r) { return r.text(); }); },
    json: function (n, o) { return get(n, o).then(function (r) { return r.json(); }); },
    blob: function (n, o) { return get(n, o).then(function (r) { return r.blob(); }); },
    shared: shared,
    sharedText: function (n, o) { return shared(n, o).then(function (r) { return r.text(); }); },
    sharedJson: function (n, o) { return shared(n, o).then(function (r) { return r.json(); }); },
  };
})();

JS
  )

;; ── 受け口 ───────────────────────────────────────────────────────────

(define (header-of req name)
  (define h (headers-assq* name (request-headers/raw req)))
  (and h (bytes->string/utf-8 (header-value h) #\?)))

(define loopback '("127.0.0.1" "::1" "::ffff:127.0.0.1"))

;; 殻から来たか(127.0.0.1 から、合鍵つき)。来たなら、入った人のアカウント(入っていなければ 'guest)。
(define (from-shell req)
  (define key (passphrase))
  (define auth (header-of req #"authorization"))
  (and key auth (member (request-client-ip req) loopback)
       (let ([given (regexp-replace #rx"^(?i:bearer) +" auth "")])
         (and (equal? (sha1 (open-input-string given)) (sha1 (open-input-string key)))
              (or (let ([a (header-of req #"x-loka-account")]) (and a (not (string=? a "")) a)) 'guest)))))

(define (query req name)
  (define v (assq name (url-query (request-uri req))))
  (and v (cdr v)))

(define (form-values req)
  (define raw (or (request-post-data/raw req) #""))
  (form-urlencoded->alist (bytes->string/utf-8 raw #\?)))

(define (form-get f name) (let ([v (assq name f)]) (if (and v (cdr v)) (cdr v) "")))

;; 道の断片。".." などは net/url が記号に直すので、文字列だけを通す(記号があれば #f)。
(define (segments req)
  (define segs (map path/param-path (url-path (request-uri req))))
  (and (andmap string? segs) segs))

(define (handle req)
  (define who (from-shell req))
  (define method (string-upcase (bytes->string/utf-8 (request-method req))))
  (define segs (or (segments req) '("..")))
  (define get? (string=? method "GET"))
  (define post? (string=? method "POST"))
  (cond
    [(not who) (plain 403 "殻(shell/)を通って来てください。\n")]
    [(and get? (pair? segs) (equal? (car segs) "open")) (serve-public (cdr segs))]
    [(eq? who 'guest)
     (if (and get? (equal? segs '("")))
         (login-page (hash-ref login-messages (or (query req 'm) "") #f) (origin-of req))
         (plain 401 "合鍵が要ります。\n"))]
    [else (inside req who method segs get? post?)]))

(define (inside req account method segs get? post?)
  (match-segs
   segs
   [("") (if get? (home-page req account) (not-found))]
   [("publish")
    (cond
      [get? (publication-page account (query req 'saved))]
      [post? (publish-post account (form-values req))]
      [else (not-found)])]
   [("loka.js") (bytes-response "text/javascript; charset=utf-8" (string->bytes/utf-8 loka-js))]
   [("settings")
    (cond
      [get? (settings-page account (equal? (query req 'saved) "1") (query req 'voice))]
      [post?
       (define names (map car choosable-tools))
       (define chosen (for/list ([kv (form-values req)] #:when (and (eq? (car kv) 'tool) (member (cdr kv) names))) (cdr kv)))
       (set-readonly-tools! account chosen)
       (redirect-to "/settings?saved=1")]
      [else (not-found)])]
   [("peek")
    (define f (if post? (form-values req) '()))
    (define target (safe-rel (if post? (form-get f 'path) (or (query req 'path) "desk"))))
    (define reason (string-trim (if post? (form-get f 'reason) (or (query req 'reason) ""))))
    (cond
      [(or (not target) (not (member (car (string-split target "/")) peekable)))
       (page "そこは開かない" (list back-home) #:code 400)]
      [post? (redirect-to (peek-href target reason))]
      [get? (peek-page target reason account)]
      [else (not-found)])]
   [("teams")
    (if post?
        (with-handlers ([exn:fail? (λ (e) (page "作れません" (list `(p ,(err-message e)) back-home) #:code 400))])
          (define t (room account "team-create" "--name" (form-get (form-values req) 'name)))
          (redirect-to (string-append "/team/" (enc (hash-ref t 'id)))))
        (not-found))]
   [("favicon.ico") (response/full 204 #f (current-seconds) #f '() '())]
   [else
    (cond
      [(and get? (pair? segs) (equal? (car segs) "shared")) (shared-file account (cdr segs))]
      [(and get? (pair? segs) (equal? (car segs) "raw")) (raw-file account (cdr segs) (string-trim (or (query req 'reason) "")))]
      [(and get? (= (length segs) 3) (equal? (car segs) "diary") (equal? (cadr segs) "public")) (diary-page account (caddr segs))]
      [(and post? (= (length segs) 3) (equal? (car segs) "team") (equal? (caddr segs) "member"))
       (define ref (cadr segs))
       (with-handlers ([exn:fail? (λ (e) (page "招けません" (list `(p ,(err-message e)) back-home) #:code 400))])
         (room account "team-add-member" "--team" ref "--account" (form-get (form-values req) 'account))
         (redirect-to (format "/team/~a?saved=1" (enc ref))))]
      [(and get? (>= (length segs) 4) (equal? (car segs) "team") (equal? (caddr segs) "raw"))
       (team-raw account (cadr segs) (cdddr segs))]
      [(and get? (= (length segs) 2) (equal? (car segs) "team") (not (string=? (cadr segs) "")))
       (team-page (cadr segs) account (equal? (query req 'saved) "1"))]
      [else (not-found)])]))

(define-syntax-rule (match-segs v [pat body ...] ... [else ebody ...])
  (let ([x v]) (cond [(equal? x 'pat) body ...] ... [else ebody ...])))

(define (not-found) (page "無い" (list back-home) #:code 404))

(define (publish-post account f)
  (define folder (string-trim (form-get f 'folder)))
  (define sites (public-sites))
  (define action (form-get f 'action))
  (cond
    [(equal? action "unpublish")
     (define site (hash-ref sites folder #f))
     (cond
       [(not site) (publication-page account #f "そのページは公開中ではありません。")]
       [(not (or (equal? (hash-ref site 'account) account) (equal? account owner-account)))
        (page "公開をやめられません" (list back-home) #:code 403)]
       [else (save-public-sites! (hash-remove sites folder)) (redirect-to "/publish?saved=unpublished" #:code 303)])]
    [(or (not (equal? action "publish")) (not (regexp-match? public-slug-rx folder)))
     (publication-page account #f "公開するフォルダーを選んでください。")]
    [(and (hash-ref sites folder #f) (not (equal? (hash-ref (hash-ref sites folder) 'account) account)))
     (publication-page account #f "その URL はすでに使われています。")]
    [(not (with-handlers ([exn:fail? (λ (_) #f)])
            (string-prefix? (hash-ref (room account "serve" "--path" (format "shared_drive/~a/index.html" folder)) 'mime "") "text/html")))
     (publication-page account #f "index.html を確認できませんでした。")]
    [else
     (save-public-sites! (hash-set sites folder (hasheq 'account account 'folder folder)))
     (redirect-to "/publish?saved=published" #:code 303)]))

(define (shared-file account rest)
  (define rel (safe-rel (string-join rest "/")))
  (if (not rel)
      (page "その道は通らない" (list back-home) #:code 400)
      (with-handlers ([exn:fail? (λ (e) (page "無い" (list `(p ,(err-message e)) back-home) #:code 404))])
        (define r (room account "read" "--path" (string-append "shared_drive/" rel)))
        (page rel (list (card (if (hash-ref r 'entries #f)
                                  (entries-html (hash-ref r 'entries) #f)
                                  `(pre ,(hash-ref r 'content ""))))
                        (if (html-name? rel) `(p (a ((href ,(raw-href (string-append "shared_drive/" rel)))) "アプリとして開く ↗")) "")
                        back-home)))))

;; ファイルを、そのままの種類で返す。HTML なら、そのまま動くアプリとして開く(日記は room.rb が出さない)。
(define (raw-file account rest reason)
  (define rel (safe-rel (string-join rest "/")))
  (if (not rel)
      (page "その道は通らない" (list back-home) #:code 400)
      (with-handlers ([exn:fail? (λ (e) (page "無い" (list `(p ,(err-message e)) back-home) #:code 404))])
        (define r (apply room account "serve" "--path" rel (if (string=? reason "") '() (list "--reason" reason))))
        (bytes-response (hash-ref r 'mime "application/octet-stream")
                        (base64-decode (string->bytes/utf-8 (hash-ref r 'base64 "")))
                        #:headers (list (header #"X-Content-Type-Options" #"nosniff"))))))

(define (diary-page account date)
  (if (not (regexp-match? date-rx date))
      (page "日付が変" (list back-home) #:code 400)
      (with-handlers ([exn:fail? (λ (e) (page "無い" (list `(p ,(err-message e)) back-home) #:code 404))])
        (define entry (room account "diary-read" "--date" date "--visibility" "public"))
        (define meta (hash-ref entry 'meta (hasheq)))
        (page date (list (muted (format "date: ~a~a" (hash-ref meta 'date date)
                                        (let ([m (hash-ref meta 'mood #f)]) (if (and m (not (equal? m ""))) (format " · mood: ~a" m) ""))))
                         (card `(pre ,(hash-ref entry 'body "")))
                         back-home)))))

(define (team-raw account ref rest)
  (define rel (safe-rel (string-join rest "/")))
  (if (or (string=? ref "") (not rel))
      (page "その道は通らない" (list back-home) #:code 400)
      (with-handlers ([exn:fail? (λ (e) (page "無い" (list `(p ,(err-message e)) back-home) #:code 404))])
        (define r (room account "team-read" "--team" ref "--path" (string-append "shared_drive/" rel)))
        (bytes-response (if (html-name? rel) "text/html; charset=utf-8" "text/plain; charset=utf-8")
                        (string->bytes/utf-8 (hash-ref r 'content ""))))))

(module+ main
  (define port (string->number (or (env "WORLD_SCREENS_PORT") "8792")))
  (eprintf "screens: http://127.0.0.1:~a/  (殻の裏で、窓口の画面)\n" port)
  (serve/servlet (λ (req)
                   (with-handlers ([exn:fail? (λ (e)
                                                (eprintf "screens: ~a\n" (err-message e))
                                                (plain 500 "転びました。\n"))])
                     (handle req)))
                 #:servlet-regexp #rx""
                 #:listen-ip "127.0.0.1"
                 #:port port
                 #:launch-browser? #f
                 #:command-line? #t
                 #:stateless? #f
                 #:banner? #f))

(module+ test
  (require rackunit)
  (check-equal? (safe-rel "a//b/") "a/b")
  (check-false (safe-rel "a/../b"))
  (check-false (safe-rel ""))
  (check-equal? (fmt-size 10) "10 B")
  (check-equal? (fmt-size 2048) "2.0 KB")
  (check-equal? (safe-name "..Bob/x") "_bob_x")
  (check-equal? (length (bundle-markers "a<!-- loka:bundle x.json -->b<!-- loka:bundle-glob notes/day*.md as days -->")) 2)
  (check-exn exn:fail? (λ () (bundle-markers "<!-- loka:bundle a --><!-- loka:bundle a -->")))
  ;; 差し込みは必ずエスケープされる
  (check-false (regexp-match? #rx"<script>" (xexpr->string `(p ,"<script>alert(1)</script>")))))
