package basetool

import "testing"

// 未转义的正则元字符不能导致整条 tag 解析失败（历史上会让 swagger 生成 panic）
func TestParseRawRegexTag(t *testing.T) {
	tags, err := Parse(`form:"pattern" validate:"regex=^\d{2}:\d{2}$"`)
	if err != nil {
		t.Fatalf("parse raw tag: %v", err)
	}
	tag, err := tags.Get("validate")
	if err != nil {
		t.Fatalf("get validate: %v", err)
	}
	if tag.Name != `regex=^\d{2}:\d{2}$` {
		t.Fatalf("unexpected value: %q", tag.Name)
	}
}

// 转义后的写法（框架生成 tag 使用）应还原成同样的正则
func TestParseEscapedRegexTag(t *testing.T) {
	tags, err := Parse(`form:"pattern" validate:"regex=^\\d{2}:\\d{2}$"`)
	if err != nil {
		t.Fatalf("parse escaped tag: %v", err)
	}
	tag, err := tags.Get("validate")
	if err != nil {
		t.Fatalf("get validate: %v", err)
	}
	if tag.Name != `regex=^\d{2}:\d{2}$` {
		t.Fatalf("unexpected value: %q", tag.Name)
	}
}

func TestEscapeTagValue(t *testing.T) {
	if got := escapeTagValue(`regex=^\d{2}$`); got != `regex=^\\d{2}$` {
		t.Fatalf("backslash escape: %q", got)
	}
	if got := escapeTagValue(`say "hi"`); got != `say \"hi\"` {
		t.Fatalf("quote escape: %q", got)
	}
	// 转义 + 解析应闭环
	tags, err := Parse(`validate:"` + escapeTagValue(`regex=^\d{2}$`) + `"`)
	if err != nil {
		t.Fatalf("parse escaped: %v", err)
	}
	if tag, _ := tags.Get("validate"); tag == nil || tag.Name != `regex=^\d{2}$` {
		t.Fatalf("round trip failed: %+v", tag)
	}
}

func TestEscapeTagValueControlChars(t *testing.T) {
	if got := escapeTagValue("a\nb\tc"); got != `a\nb\tc` {
		t.Fatalf("control escape: %q", got)
	}
}
