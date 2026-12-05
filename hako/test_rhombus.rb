require "minitest/autorun"
require "tmpdir"
require_relative "lib/hako"

# run_rhombus(試作)。Racket と走り手(rhombus/install.sh)と Landlock の箱が要る。
class HakoRhombusTest < Minitest::Test
  def setup
    skip "Racket が必要" unless File.executable?(Hako::Box::RACKET)
    skip "走り手が必要(rhombus/install.sh)" unless File.exist?(Hako::Box::RHOMBUS_RUNNER)
    skip "Linux の箱が必要" unless RUBY_PLATFORM.include?("linux") && File.executable?("/usr/local/bin/loka-sandbox")

    @root = Dir.mktmpdir("hako-test-")
    @box = Hako::Box.new(root: @root, quota: 1024 * 1024, out_max: 8192, timeout: 10)
    @box.mkdir("desk/project")
    @box.write("desk/project/a.md", "see http://example.org\n")
    @box.write("desk/project/b.md", "nothing here\n")
  end

  def teardown
    FileUtils.remove_entry(@root) if @root && File.exist?(@root)
  end

  EDIT = <<~RHOMBUS
    for (f in loka.text_files(".", ".md")):
      when loka.edit(f, fun (s): s.replace("http://", "https://", ~all: #true))
      | println("changed " +& f)
  RHOMBUS

  def run_edit(accept: nil)
    @box.run_rhombus(EDIT, paths: ["desk/project"], cwd: "desk/project", accept: accept)
  end

  def test_code_without_changes_finishes_in_one_call
    result = @box.run_rhombus("1 + 2", paths: ["desk/project"])

    assert_equal 0, result[:status]
    assert_equal "done", result[:phase]
    assert_equal "3\n", result[:out]
    assert_nil result[:draft]
  end

  def test_changes_are_only_a_draft_until_accepted
    draft = run_edit

    assert_equal 0, draft[:status]
    assert_equal "changed ./a.md\n", draft[:out]
    assert_equal ["desk/project/a.md"], draft[:draft][:changed]
    assert_includes draft[:draft][:diff], "+see https://example.org"
    assert_equal [], draft[:changed]
    assert_equal "see http://example.org\n", @box.cat("desk/project/a.md")[:content]

    done = run_edit(accept: draft[:draft][:hash])

    assert_nil done[:draft]
    assert_equal ["desk/project/a.md"], done[:changed]
    assert_equal "see https://example.org\n", @box.cat("desk/project/a.md")[:content]
  end

  def test_accept_is_refused_when_the_files_changed_after_the_draft
    draft = run_edit
    @box.write("desk/project/a.md", "see http://example.org twice http://x\n")

    again = run_edit(accept: draft[:draft][:hash])

    assert_match(/合わない/, again[:draft][:refused])
    refute_equal draft[:draft][:hash], again[:draft][:hash]
    assert_equal "see http://example.org twice http://x\n", @box.cat("desk/project/a.md")[:content]
  end

  def test_compile_errors_stop_before_anything_runs
    result = @box.run_rhombus("println(\"ran\")\nprintln(nope)", paths: ["desk/project"])

    assert_equal 2, result[:status]
    assert_equal "compile", result[:phase]
    assert_equal "", result[:out]
    assert_match(/code\.rhm:2:.*nope: unbound identifier/, result[:err])
  end

  def test_runtime_errors_are_reported_as_run_phase
    result = @box.run_rhombus("println(\"before\")\nerror(\"boom\")", paths: ["desk/project"])

    assert_equal 1, result[:status]
    assert_equal "run", result[:phase]
    assert_equal "before\n", result[:out]
    assert_match(/boom/, result[:err])
  end

  def test_the_box_keeps_writes_inside_the_copy
    code = %q{filesystem.write_string("/tmp/hako-rhombus-escape", "x", ~exists: #'truncate)}
    result = @box.run_rhombus(code, paths: ["desk/project"])

    assert_equal 1, result[:status]
    refute File.exist?("/tmp/hako-rhombus-escape")
  end

  def test_endless_code_times_out
    box = Hako::Box.new(root: @root, quota: 1024 * 1024, out_max: 8192, timeout: 3)
    result = box.run_rhombus("fun loop(): loop()\nloop()", paths: ["desk/project"])

    assert result[:timed_out]
    assert_equal "timeout", result[:phase]
  end
  REMOVE = %q{filesystem.delete("b.md")}

  def test_dangers_must_be_copied_word_for_word
    draft = @box.run_rhombus(REMOVE, paths: ["desk/project"], cwd: "desk/project")
    dangers = draft[:draft][:dangers]
    assert_equal ["消す: desk/project/b.md"], dangers

    only_hash = @box.run_rhombus(REMOVE, paths: ["desk/project"], cwd: "desk/project", accept: draft[:draft][:hash])
    assert_match(/ack が dangers と合わない/, only_hash[:draft][:refused])
    assert @box.cat("desk/project/b.md")[:content]

    wrong = @box.run_rhombus(REMOVE, paths: ["desk/project"], cwd: "desk/project", accept: draft[:draft][:hash], ack: ["消す: b.md"])
    assert_match(/ack が dangers と合わない/, wrong[:draft][:refused])

    done = @box.run_rhombus(REMOVE, paths: ["desk/project"], cwd: "desk/project", accept: draft[:draft][:hash], ack: dangers)
    assert_nil done[:draft]
    assert_equal ["desk/project/b.md"], done[:removed]
  end

  def test_a_big_shrink_is_a_danger
    @box.write("desk/project/a.md", "x" * 200 + "\n")
    draft = @box.run_rhombus(%q{filesystem.write_string("a.md", "short", ~exists: #'truncate)}, paths: ["desk/project"], cwd: "desk/project")
    assert_equal ["半分より小さくなる: desk/project/a.md(201 → 5 バイト)"], draft[:draft][:dangers]
  end

  def test_safe_edits_need_no_ack
    draft = run_edit
    assert_nil draft[:draft][:dangers]
  end
  def test_the_hash_is_random_and_works_only_once
    first = run_edit
    second = run_edit
    refute_equal first[:draft][:hash], second[:draft][:hash]
    assert_match(/\A[0-9a-f]{16}\z/, first[:draft][:hash])

    done = run_edit(accept: first[:draft][:hash])
    assert_equal ["desk/project/a.md"], done[:changed]

    @box.write("desk/project/a.md", "see http://example.org\n")
    again = run_edit(accept: first[:draft][:hash])
    assert_match(/預かっていない/, again[:draft][:refused])
    assert_equal "see http://example.org\n", @box.cat("desk/project/a.md")[:content]
  end

  def test_a_made_up_hash_is_refused
    result = run_edit(accept: "0123456789abcdef")
    assert_match(/預かっていない/, result[:draft][:refused])
    result = run_edit(accept: "../../etc/passwd")
    assert_match(/預かっていない/, result[:draft][:refused])
  end

  def test_a_wrong_ack_keeps_the_same_hash
    draft = @box.run_rhombus(REMOVE, paths: ["desk/project"], cwd: "desk/project")
    hash = draft[:draft][:hash]
    wrong = @box.run_rhombus(REMOVE, paths: ["desk/project"], cwd: "desk/project", accept: hash, ack: ["消す"])
    assert_equal hash, wrong[:draft][:hash]
    done = @box.run_rhombus(REMOVE, paths: ["desk/project"], cwd: "desk/project", accept: hash, ack: draft[:draft][:dangers])
    assert_equal ["desk/project/b.md"], done[:removed]
  end
end
