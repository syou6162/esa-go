# esa-go

esa.io の REST client とラクガキ帳（scratchpad）のロジック、記事本文の記法ルールを提供する Go module です。

## パッケージ

| パッケージ | import path | 役割 |
| --- | --- | --- |
| `esa` | `github.com/syou6162/esa-go/esa` | esa.io REST client |
| `scratchpad` | `github.com/syou6162/esa-go/scratchpad` | ラクガキ帳の本文フォーマットに関する純ロジック |
| `textstyle` | `github.com/syou6162/esa-go/textstyle` | 記事本文の Markdown 記法・日本語約物の記法ルール |

設計方針は [`docs/design-guidelines.md`](docs/design-guidelines.md)、scratchpad の仕様は [`docs/scratchpad-spec.md`](docs/scratchpad-spec.md)、記法ルールの仕様は [`docs/textstyle-spec.md`](docs/textstyle-spec.md) にまとめています。

## 記事を読み取って更新するとき

`SearchByCategory` が `esa.ErrNotFound` を返すのは、`total_count` が 0 で `posts` が空の配列のときだけです。検索結果が欠けている場合や件数と矛盾する場合は別のエラーを返します。`errors.Is(err, esa.ErrNotFound)` で新規作成の要否を判定し、それ以外のエラーでは処理を中断してください。

`GetPost`、`SearchByCategory`、`SearchPosts` とリビジョンの取得では、`body_md` が空文字列の記事を読み取れます。フィールドの欠落や `null` は既存の本文を消さないようにエラーにします。書き込み後に通信が切れた場合や応答が壊れている場合、サーバー側ではすでに変更が反映されている可能性があります。再送前に記事の状態を確認してください。

`UpdatePostBodyOnly` は既定では後から送った本文で上書きします。[esa.io の 3-way merge](https://docs.esa.io/posts/102#original_revisionについて) を使うには、編集前に取得した同じ記事の値を `OriginalRevision` に指定します。元の本文は空文字列でも構いません。リビジョン番号は正の整数、最終更新者は空でない `screen_name` が必要です。

```go
updated, err := client.UpdatePostBodyOnly(ctx, esa.UpdatePostBodyOnlyInput{
    PostNumber: post.Number,
    BodyMD:     newBody,
    Message:    "本文を更新",
    OriginalRevision: &esa.OriginalRevision{
        BodyMD: post.BodyMD,
        Number: post.RevisionNumber,
        User:   post.UpdatedBy.ScreenName,
    },
})
```

このマージは、版が異なると書き込みを拒否する操作（CAS）ではありません。競合した内容も保存されることがあります。`err == nil` でも `updated.Overlapped` が `true` なら、保存後の本文 `updated.BodyMD` を確認してください。

## Revision API について（beta）

`esa.Client` の `ListRevisions` / `GetRevision` / `CompareRevisions` / `RollbackRevision` が叩く esa.io の Revision API は beta 公開で、[公式の API ドキュメント](https://docs.esa.io/posts/102) には未記載です。一次情報は [esa-ruby の README](https://github.com/esaio/esa-ruby) と [esa-mcp-server #338](https://github.com/esaio/esa-mcp-server/pull/338) の API 定義で、仕様は予告なく変わる可能性があります。

`RollbackRevision` は指定リビジョンのタイトル・カテゴリ・タグ・本文へ記事を戻し、その結果を新しい最新リビジョンとして積みます（履歴は消えません）。`WIP` と `Message` は任意で、nil のときはリクエスト body に含めず esa.io の既定動作に任せます。最新リビジョン自身への rollback は esa.io が HTTP 400 を返しますが、理由は machine-readable な形では返らないため、esa-go は status code と response body を error message に載せてそのまま返し、解釈は呼び出し側に委ねます。記事・リビジョンが存在しない場合は参照系（`ListRevisions` / `GetRevision` / `CompareRevisions`）が `esa.ErrNotFound` になります。

## ローカルでの検証

```bash
gofmt -l .
go vet ./...
go test ./...
go build ./...
```

`gofmt -l .` の出力が空であること、`go vet` / `go test` / `go build` がエラーなく完了することを確認してください。

### プロパティテストと fuzzing

`go test ./...` では、各 fuzz test の固定入力も検証します。追加の入力を探索するときは対象を一つ指定します。たとえば本文を保存して読み直したときに、改行の正規化を除いて本文・ID・順序が保たれることを次のコマンドで検証できます。

```bash
go test ./scratchpad -run '^$' -fuzz '^FuzzEntryRoundTrip$' -fuzztime=30s
```

失敗時は Go が出力した再現コマンドで入力を確認し、修正と一緒に `testdata/fuzz` の反例か、読みやすい回帰テストを残してください。

### CI と追加の検証

- PR と main への push で通常のテストに加えて `go test -race ./...` を実行します。PR ではマージ先とマージ予定のコードを比較します。`go list` で公開パッケージの import パスと宣言名の削除・変更を、`apidiff` で公開 API の非互換な差分を検出すると失敗します。入力の扱いなどの振る舞いは回帰テストで確認します。
- scratchpad、textstyle、go.mod、go.sum またはワークフローの変更時に `go test -run '^$' -bench . -benchmem -benchtime=500ms ./scratchpad ./textstyle` を実行します。所要時間と割り当て量はジョブのログで比較できます。時間の揺れによる合否判定は行いません。
- [Extended tests](https://github.com/syou6162/esa-go/actions/workflows/deep-tests.yml) は毎週月曜 03:17 (JST) と手動実行時に各 fuzz target を 60 秒探索します。このワークフローを変更する PR では各 5 秒です。失敗入力は `fuzz-reproducers` に保存します。
- 同じワークフローで Gremlins によるミューテーションテストを実行します。検出率が 90% 未満の場合や実行エラー、タイムアウトがある場合は失敗します。`mutation-results` の未検出箇所を確認し、挙動が変わる場合はテストを追加します。判定値は初回の検出率 (約 98%) に余裕を持たせたものです。

## ライセンス

MIT License（[LICENSE](./LICENSE) を参照）
