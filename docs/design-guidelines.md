# esa-go 設計方針

この文書は、`github.com/syou6162/esa-go` を複数の利用側アプリケーションから安全に使える public module として保つための設計方針を定めます。

## 入力は境界で parse する

外部から受け取った文字列や数値は、利用側の処理へ渡す前に意味のある型へ parse します。parse に成功した値は、その型が表す不変条件を満たしているものとして扱い、下流の各関数で primitive の妥当性を繰り返し疑いません。

parse に失敗した入力を、trim、既定値、zero value などで黙って救済してはいけません。入力の前後の whitespace が仕様上意味を持つ場合は、raw input を変更せずに reject します。

誤用しやすい値には専用型を使います。たとえば `TimestampID` は単なる文字列ではなく、`ParseTimestampID` の成功後に規則を満たす値として扱います。

## parse 後の値を補正しない

parse 済みの値を下流で防御的に trim、正規化、既定値置換してはいけません。特に scratchpad の本文、Markdown、entry text では whitespace や newline が表示内容と構造の一部です。入力を保持したまま処理し、許可できない構造はエラーにします。

正規化が仕様として定義されている場合だけ、境界で明示的に行います。たとえば本文 parser が CRLF と CR を LF に統一する場合、その変換は parser の責務として一度だけ行います。

## fallback より失敗を優先する

基本動作は、reject、error propagation、または呼び出し側が観測できる failure です。unknown な入力、欠落した必須値、decode failure、外部 API の異常を、成功や既定値へ黙って変換してはいけません。

呼び出し側が処理を分岐する失敗には、sentinel error または typed error を使います。呼び出し側は error message の文字列比較ではなく、`errors.Is` や `errors.As` で判定できるようにします。

invalid input や empty input を、成功を意味する zero value に潰してはいけません。空入力が仕様上「今日」などの意味を持つ場合は、その規則を公開 API に明記し、暗黙の fallback と区別します。

## unknown な値は fail-closed に扱う

enum、形式、操作種別、許可リストなどの unknown な値を、適当な default として受理しません。解釈できない値は reject します。

allowlist は fail-closed で評価します。許可されていることを確認できない値は拒否し、許可タグやカテゴリなどのアプリ固有ポリシーは利用側から明示的に渡します。

## エラーには診断情報を含める

エラーには、可能な範囲で対象、実行した操作、具体的な理由を含めます。下位層のエラーは `%w` で wrap し、`errors.Is` / `errors.As` による判定可能性を保ちます。

一方、エラーメッセージに秘密情報を含めてはいけません。

- URL の query と fragment をそのまま表示しない
- URL の userinfo/password を表示しない
- token や `Authorization` header の値を表示しない
- 外部 upload provider などの URL が含まれる下位エラーも redaction する
- malformed URL を raw のまま error に echo しない

redaction は表示用の error message に適用し、機械判定に必要な wrapped error の関係は維持します。

## 小さな role interface を提供する

interface は利用者が必要とする機能のまとまりごとに分けます。たとえば投稿の read、write、本文だけの update、画像 upload などを別 role として提供し、利用側アプリケーションが必要な role だけを合成できるようにします。

esa-go は全部入りの `Client` interface を export しません。利用側は自分の package 内で必要なメソッドだけを持つ private interface を定義できます。

`NewClient` は具象型を返します。利用側が role interface を必要とする場合は、その具象型を代入して使います。

HTTP client のテストでは `httptest.Server` を使い、method、path、query、header、payload、response の decode を通信層のテストとして検証します。利用側アプリケーションの workflow テストは、role interface の spy を使って HTTP の詳細から分離します。

## esa の実装とテストの配置

記事の取得・更新は [post.go](../esa/post.go)、検索は [search.go](../esa/search.go)、履歴は [revision.go](../esa/revision.go)、添付は [upload.go](../esa/upload.go) から読めます。操作に固有の入力型や interface は関連する処理と同じファイルに置きます。共通の HTTP 処理は [client.go](../esa/client.go)、エラーの組み立ては [errors.go](../esa/errors.go)、表示時のマスキングは [redact.go](../esa/redact.go) で扱います。

機能ごとのテストは対応する `*_test.go` に置きます。複数の操作を比較する場合は [http_contract_test.go](../esa/http_contract_test.go) や [write_contract_test.go](../esa/write_contract_test.go) で、操作による違いが分かるようにします。

### 通信処理を変更するとき

- `doAPI` は esa の認証情報を付けてリクエストを送ります。添付ポリシーの取得には使いますが、外部ストレージへのアップロードは `uploadToStorage` に分け、認証情報を送らないようにします。ストレージ側で成功と扱うのは 200・201・204 です。
- 記事の取得と履歴の参照では 404 を `ErrNotFound` として扱います。検索と書き込みの 404 は通常の HTTP エラーです。`SearchByCategory` で新規作成の根拠になるのは、正常な応答で明示された 0 件だけです。
- 記事の書き込みには非公開の `postFields` を使います。nil のフィールドは送信せず、明示された空文字列・false・空配列はそのまま送信します。本文だけの更新ではタグを省略し、タグの更新で空配列を送るとすべてのタグを外します。

## package の責務を分ける

### `esa` package

`esa` package は esa.io API の wire mechanics を担当します。

- HTTP request/response の組み立て
- authentication header
- endpoint と pagination
- JSON encode/decode
- esa API の response model
- HTTP error と安全な URL redaction
- esa API に対する role interface

本文の意味、記事名の policy、カテゴリの組み立て、タグの allowlist、利用側の workflow は担当しません。

### `scratchpad` package

`scratchpad` package は scratchpad 本文の format と domain validation を担当します。

- `TimestampID`
- anchor と entry URL
- entry の parse/serialize
- 降順 ordering
- timestamp collision avoidance
- text/title validation
- pure な entry manipulation

team、カテゴリ prefix、記事名、許可タグ、日付の利用側 policy は package に固定しません。

### `textstyle` package

`textstyle` package は、記事の format をまたいで使い回せる本文の記法ルールを担当します。

- `Validate`: 全角 colon、全角 parentheses、行頭の中黒 `・` の reject
- `ValidateHeading` / `ValidateBold`: format によって許容したいかどうかが変わる Markdown 記法の reject

どの format でも守りたいルールだけを `Validate` に置き、format 次第で判断が変わるルールは個別の function として export します。呼び出し側は必要なものを組み合わせます。

特定の format にだけ意味があるルールは持ちません。たとえば scratchpad entry の separator である `---` や、entry の先頭に anchor を連結することが前提のルールは `scratchpad` package に残します。新しい format を追加する場合は、記法ルールを書き写すのでなく `textstyle` を呼び、その format 固有の issue と結合して validation error を作ります。

### 利用側アプリケーション

利用側アプリケーションは、次の責務を担当します。

- workflow と esa API 呼び出しの組み合わせ
- team、カテゴリ、記事名、タグなどの設定
- 日付や曜日の policy
- lock による直列化などのアプリ固有の並行制御
- protocol adapter、tool result、設定ファイルの読み込み

esa-go はこれらへ依存せず、利用側が必要な順序付けや retry、revision を使った競合処理を選べるようにします。
