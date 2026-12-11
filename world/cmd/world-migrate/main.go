// world-migrate は、前の部屋から新しい部屋へ、ひとりの住人の持ち物を運ぶ。
//
//	world-migrate -from /data -to /data-next -account kuro43_ -dry-run   何を運ぶかだけ見る
//	world-migrate -from /data -to /data-next -account kuro43_            運ぶ
//
// 前の部屋は読むだけ。運び先は、空か、まだ無い場所だけ。
// 運んだら、運び先の state/moved-in.json に報告を置く。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"loka/world/internal/movein"
)

func main() {
	from := flag.String("from", "", "前の部屋の WORLD_DATA(room/ と state/ を持つ)")
	to := flag.String("to", "", "新しい部屋の WORLD_DATA(空か、まだ無い場所)")
	account := flag.String("account", "kuro43_", "運ぶ住人")
	dry := flag.Bool("dry-run", false, "何も書かずに、何を運ぶかだけを出す")
	asJSON := flag.Bool("json", false, "報告を JSON で出す")
	flag.Parse()

	rep, err := movein.Run(movein.Plan{Src: *from, Dst: *to, Account: *account, DryRun: *dry})
	if err != nil {
		fmt.Fprintln(os.Stderr, "運べなかった:", err)
		os.Exit(1)
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.Encode(rep)
		return
	}
	verb := "運んだ"
	if rep.DryRun {
		verb = "運ぶ予定(まだ何も書いていない)"
	}
	fmt.Printf("%s: %s\n", verb, rep.Account)
	fmt.Printf("  ファイル %d こ(%d バイト)、うち日記 %d こ\n", len(rep.Files), rep.Bytes, rep.Diary)
	fmt.Printf("  タスク %d こ、うち終わったもの %d こ\n", rep.Tasks, rep.TasksDone)
	if len(rep.OtherAccounts) > 0 {
		fmt.Printf("  ほかの住人(運んでいない): %v\n", rep.OtherAccounts)
	}
	if len(rep.Skipped) > 0 {
		fmt.Printf("  運ばなかったもの %d こ:\n", len(rep.Skipped))
		for _, s := range rep.Skipped {
			fmt.Printf("    %s … %s\n", s.Path, s.Why)
		}
	}
	if !rep.DryRun {
		fmt.Printf("  報告: %s/state/%s\n", *to, movein.ReportFile)
	}
}
