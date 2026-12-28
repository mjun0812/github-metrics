package main

import "github.com/mjun0812/github-metrics/internal/metadata"

// localeStrings collects every locale-varying literal the generator
// emits into a page: section headings, table column headers, the
// sample caption, and the References-list labels. The AUTOGEN marker
// text is intentionally NOT localized — the markers are structural
// anchors used by the extract/preserve regex and must stay stable
// across locales so re-runs of `mise run docs` are idempotent.
type localeStrings struct {
	// Code is the locale identifier used for internal branching
	// (`en`, `ja`).
	Code string
	// FileSuffix is appended to the slug when computing the output
	// path (English uses the canonical no-suffix form).
	FileSuffix string

	// Section headings (rendered as `## <Heading>` / `### <Heading>`).
	PluginHeading       string // used as `# {PluginHeading}: <slug>`
	SampleHeading       string
	WhenToUseHeading    string
	InputsHeading       string
	UsageHeading        string
	GHActionSubheading  string
	CLISubheading       string
	RequirementsHeading string
	NotesHeading        string
	ReferencesHeading   string

	// Prose emitted in the auto-generated Sample block.
	SampleCaption            string
	NoStandaloneSampleNotice string
	// SamplePendingNotice stands in for a sample not rendered yet.
	SamplePendingNotice string
	// VariantIntro introduces a sample with other inputs; %s lists them,
	// joined by VariantInputSeparator.
	VariantIntro          string
	VariantInputSeparator string

	// Input-table column headers.
	InputColName     string
	InputColDesc     string
	InputColDefault  string
	InputColRequired string
	InputColType     string
	// InheritsNote is appended to the description of an input whose
	// metadata declares `inherits`, including any leading separator;
	// %s is the linked core input name.
	InheritsNote string
	// WarningNote is appended to the description of an input whose
	// metadata declares a `warning`, including any leading separator;
	// %s is the warning, translated through Warnings when listed there.
	WarningNote string
	Warnings    map[string]string
	// ZeroNote is shown in a number input's type when metadata
	// declares a `zero` behaviour; %s is that behaviour, translated
	// through ZeroBehaviours when listed there. Upstream's `disable`
	// turns the limit or filter off, so it reads as no limit.
	ZeroNote       string
	ZeroBehaviours map[metadata.Zero]string
	// ValuesNote is shown in a string or array input's type when
	// metadata declares `values`; %s lists them.
	ValuesNote string

	// Small labels inside the table body.
	YesLabel                 string
	NoLabel                  string
	NoDescriptionPlaceholder string
	NoInputsNotice           string

	// References-list prose.
	RefActionYml   string
	RefMetadataYml string
	RefSupports    string
	RefScopes      string
}

var enStrings = localeStrings{
	Code:                     "en",
	FileSuffix:               "",
	PluginHeading:            "Plugin",
	SampleHeading:            "Sample",
	WhenToUseHeading:         "When to use",
	InputsHeading:            "Configuration (inputs)",
	UsageHeading:             "Usage",
	GHActionSubheading:       "GitHub Action",
	CLISubheading:            "CLI",
	RequirementsHeading:      "Requirements",
	NotesHeading:             "Notes",
	ReferencesHeading:        "References",
	SampleCaption:            "Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.",
	NoStandaloneSampleNotice: "This plugin emits no standalone SVG; its inputs are documented below.",
	SamplePendingNotice:      "No sample has been rendered yet: the regen-doc-samples workflow adds it.",
	VariantIntro:             "With %s:",
	VariantInputSeparator:    ", ",
	InputColName:             "Input",
	InputColDesc:             "Description",
	InputColDefault:          "Default",
	InputColRequired:         "Required",
	InputColType:             "Type",
	InheritsNote:             " (inherits %s)",
	WarningNote:              " (**%s**)",
	ZeroNote:                 "0: %s",
	ValuesNote:               "values: %s",
	ZeroBehaviours: map[metadata.Zero]string{
		"disable":     "no limit",
		"max":         "up to the maximum",
		"account age": "since account creation, up to the maximum",
	},
	YesLabel:                 "yes",
	NoLabel:                  "no",
	NoDescriptionPlaceholder: "(no description)",
	NoInputsNotice:           "(This plugin has no dedicated inputs.)",
	RefActionYml:             "canonical input schema",
	RefMetadataYml:           "upstream metadata",
	RefSupports:              "Supported account types",
	RefScopes:                "Required scopes",
}

var jaStrings = localeStrings{
	Code:                     "ja",
	FileSuffix:               ".ja",
	PluginHeading:            "プラグイン",
	SampleHeading:            "サンプル",
	WhenToUseHeading:         "利用シーン",
	InputsHeading:            "設定 (inputs)",
	UsageHeading:             "使い方",
	GHActionSubheading:       "GitHub Action",
	CLISubheading:            "CLI",
	RequirementsHeading:      "前提条件",
	NotesHeading:             "備考",
	ReferencesHeading:        "参考",
	SampleCaption:            "`--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。",
	NoStandaloneSampleNotice: "このプラグインは単独の SVG を出力しません。以下の入力設定を参照してください。",
	SamplePendingNotice:      "サンプルはまだレンダリングされていません。regen-doc-samples ワークフローが追加します。",
	VariantIntro:             "%s を指定した場合:",
	VariantInputSeparator:    "、",
	InputColName:             "入力",
	InputColDesc:             "説明",
	InputColDefault:          "既定値",
	InputColRequired:         "必須",
	InputColType:             "型",
	InheritsNote:             "(%s を継承)",
	WarningNote:              "(**%s**)",
	Warnings: map[string]string{
		"not implemented": "未実装",
		"random sorts by stars, as this project does not shuffle topics":                                                                        "randomを指定するとスター数順に並びます。このプロジェクトはトピックをランダムに並べ替えません",
		"upstream shows every contribution, while this project shows 5 unless set; 0 shows up to the maximum":                                   "アップストリームはすべての貢献を表示しますが、このプロジェクトは未指定時に5件を表示します。0を指定すると最大値まで表示します",
		"capped at 100, the most a GitHub GraphQL connection returns, so a larger value acts as 100":                                            "GitHub GraphQLで一度に取得できる上限は100件です。100を超える値を指定しても100件まで取得します",
		"private repositories are cloned anonymously, unlike upstream, so their clone fails and they are reported as errors instead of counted": "アップストリームと異なり、プライベートリポジトリは認証なしでクローンするため、クローンに失敗し、集計されずにエラーとして報告されます",
		"private repositories are cloned anonymously, so their clone fails and they are left out of the estimates and reported as errors":       "プライベートリポジトリは認証なしでクローンするため、クローンに失敗し、見積もりから除外されてエラーとして報告されます",
	},
	ZeroNote:   "0: %s",
	ValuesNote: "値: %s",
	ZeroBehaviours: map[metadata.Zero]string{
		"disable":     "制限なし",
		"no limit":    "制限なし",
		"none":        "なし",
		"max":         "最大値まで",
		"account age": "アカウント作成日から（最大値まで）",
	},
	YesLabel:                 "yes",
	NoLabel:                  "no",
	NoDescriptionPlaceholder: "(説明なし)",
	NoInputsNotice:           "(このプラグインには専用の入力はありません。)",
	RefActionYml:             "入力スキーマのリファレンス",
	RefMetadataYml:           "upstream 由来の metadata",
	RefSupports:              "対応アカウント種別",
	RefScopes:                "必要なスコープ",
}
