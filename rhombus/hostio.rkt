#lang racket/base
;; 箱の中の Rhombus と、ホスト(殻)のあいだの細い管。1 行に JSON の文字列を一つ。
;;   出す: 走り手が預けた、もとの stdout(本文の println は別の管に集める)
;;   聞く: stdin(ホストの返事だけが来る)
;; ここを直接使っても、ホストは何も信じない(段・下書き・はいは、ホストが確かめる)。
(provide host-out host-request)

(define host-out (make-parameter #f))

;; text … JSON の文字列。返すのも JSON の文字列。
(define (host-request text)
  (define out (host-out))
  (unless out (error 'loka "ホストにつながっていない(rhombus_eval の中でだけ呼べる)"))
  (write-string text out)
  (newline out)
  (flush-output out)
  (define line (read-line (current-input-port) 'linefeed))
  (when (eof-object? line) (error 'loka "ホストが返事をしなかった"))
  line)
