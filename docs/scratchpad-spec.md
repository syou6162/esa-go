# scratchpad 仕様

## 目的と背景

scratchpad は、esa.io 上の一つの記事へ、メモ・出来事・会話ログなどを時系列の entry として追記していく仕組みです。日単位で一つの記事を扱い、その記事の中に複数の entry を保存します。

この形式により、記事を通常の Markdown として読める状態を保ちながら、各 entry を timestamp で参照できます。新しい entry は記事の先頭側に置き、既存 entry を失わずに追加・更新・削除できることを不変条件とします。

記事の検索、作成、更新をどの順序で行うか、記事を誰が所有するか、どのカテゴリ・記事名・タグを使うかは利用側アプリケーションの責務です。

### なぜこの形式を使うか

scratchpad の本文は、esa.io の Web UI で人間がそのまま読める Markdown でありながら、プログラムから個々の entry を安定して参照・更新できる必要があります。各 entry の先頭に TimestampID を含む anchor を置くことで、entry 単位の fragment URL を作れます。entry を separator で区切り、TimestampID の降順で並べることで、最新のメモを記事の先頭で読める状態を保ちつつ、既存 entry の境界と識別子を失わずに read-modify-write できます。

この文書では、その本文 format と entry 操作に共通する pure な仕様だけを定義します。記事の検索・作成や日付の決定など、複数の esa API 呼び出しを組み合わせる手順は利用側アプリケーションが決めます。

## 用語

- **post**: esa.io の一つの記事。日単位の scratchpad の保存先です。
- **entry**: post の本文中に保存される一件のメモ。`TimestampID` と本文 text から構成されます。
- **TimestampID**: entry を識別する 12 桁の timestamp ID。
- **anchor**: entry の先頭に置く HTML anchor。ID への fragment link としても機能します。
- **separator**: entry 同士を区切る Markdown の水平線。

## 本文フォーマット

本文の読み書きは [body.go](../scratchpad/body.go)、メモの検索・編集は [entries.go](../scratchpad/entries.go)、ID の衝突回避は [timestamp_collision.go](../scratchpad/timestamp_collision.go) に実装しています。

各 entry は次の形で表します。

```text
<a id="HHMMSSffffff" href="#HHMMSSffffff">HH:MM</a> text
```

anchor の後には半角スペースを一つ置き、その後に entry の text を続けます。text 内の newline は保持します。

entry 同士は separator line で区切ります。serialize された各 entry の末尾には `\n\n---` を置き、複数 entry の間にはさらに `\n\n` を置きます。そのため、separator は本文上では水平線の行として現れ、parser は `\n---` を entry boundary として認識します。行頭が `---` でも、後述の表の区切り行は本文として保持します。`---` の直後に改行なしで次の anchor が続く既存の形式も、次のメモの本文に `|` が含まれていても別の entry として読み取ります。末尾には serialize によって空の block が生じますが、parser はそれを許容します。

parser は CRLF と CR を LF に正規化してから entry を分割します。text が単独の CR で終わる場合、serialize 時にその CR を CRLF にしてから separator を付け、text 末尾の改行を保持します。anchor がない block、anchor の ID が不正な block、許可されない構造は parse error になります。

parse と serialize は entry の TimestampID と text、および TimestampID 降順の不変条件を保持します。入力の改行を LF に正規化することや separator を canonical な形で出力することは許可されますが、parse した entry の text を別の内容へ変換してはいけません。従って、許可された本文を parse して serialize した結果は byte-for-byte の同一性ではなく、entry の値と domain 上の順序を保つ round-trip になります。

## TimestampID

TimestampID は次の 12 桁です。

```text
HHMMSSffffff
```

- `HH`: 00 から 23
- `MM`: 00 から 59
- `SS`: 00 から 59
- `ffffff`: microsecond の 6 桁

`time.Time` から生成する場合、時・分・秒はその値から取り、fractional part は nanosecond を microsecond に変換して 6 桁で表します。

入力はちょうど 12 桁の ASCII 数字でなければなりません。時・分・秒の範囲外は reject します。TimestampID は opaque な値型で、`ParseTimestampID` または `NewTimestampIDFromTime` を経由してのみ生成できます。zero value は unset を表し、`String`、`DisplayTime`、`AnchorHTML` は空文字列を返します。TimestampID は parse 成功後に専用型として扱い、下流の処理で raw string を再検証しません。

TimestampID の生成関数は渡された `time.Time` を使って ID を作るだけで、日付の選択やタイムゾーン policy を決めません。利用側が JST の時刻を渡す必要がある場合は、その変換を利用側で行います。空の日付を今日として扱う、日付を JST 基準で解釈する、日付から記事の category を選ぶといった fallback と policy は、この package および esa-go が持つ責務ではありません。

### 一意性と衝突回避

一つの post 内で TimestampID は一意でなければなりません。保存済みの本文に同じ ID の entry が複数あると、どのメモを編集するか特定できません。`ParseEntries` は重複した ID と最初の出現箇所、重複箇所の block 番号を含むエラーを返します。途中まで読み取った entry も返しません。

新規の entry に使いたい ID が既に存在する場合は、`MakeUniqueTimestamp` が numeric ID を最小限だけ増分して、parse 可能で未使用の ID を選びます。

元の ID に数値として 1 から 999,999 までを足した範囲で、時刻として有効かつ未使用の最小の ID を選びます。たとえば `123458999999` の次は `123459000000` です。一方、`123459999999` が使用済みの場合は、範囲内の候補がすべて不正な時刻になるためエラーを返します。次の分の `123500000000` には繰り上げません。

この collision avoidance は entry data を壊さないための pure logic です。同じ post を複数の処理が同時に更新する場合の lock や cross-process coordination は含みません。

## entry の順序と collection 操作

本文は TimestampID の降順、つまり新しい entry から古い entry の順に serialize します。

`Sorted` は元の slice を変更せず、降順の copy を返します。`Update` と `Delete` も、元の collection を意図せず変更しないように扱います。

`Add` は receiver がすでに降順であることを前提に、該当位置へ entry を追加します。同じ TimestampID があれば entry を置き換えます。利用側は、未整列の入力を `Add` へ渡す前に `Sorted` を使う必要があります。

`Update` は指定された TimestampID の entry だけを置き換え、TimestampID と他の entry を保持します。指定された TimestampID が存在しない場合は collection を変更せず、入力のコピーを返します。`Delete` は指定された TimestampID の entry だけを削除し、他の entry の順序と内容を保持します。指定された TimestampID が存在しない場合も collection の内容を変更せず、入力のコピーを返します。

空の `Entries` は有効な collection です。`Sorted`、`Find`、`FindBy` は空の結果を返し、`Body` は空文字列を返します。空 collection への `Add` は一件の entry を含む collection を作り、`Update` と `Delete` は入力の内容を変えずに空 collection のコピーを返します。

`Entry.DisplayTime` は TimestampID の `HH:MM` 表現を返し、`Entry.FirstLine` は text を newline で分けて最初の非空行を前後 trim した値を返します。text が空、または空白行だけの場合、`FirstLine` は空文字列を返します。これらは表示用の pure accessor であり、entry の text 自体を変更しません。

## 本文の validation

本文 text では、記事本文に共通の記法ルールと、entry format 固有のルールの両方を reject します。

共通の記法ルール（全角 colon、全角 parentheses、行頭の中黒 `・`）は `textstyle.Validate` が持ちます。加えて、entry 本文では Markdown heading と Markdown bold syntax も許容しないため、`textstyle.ValidateHeading` と `textstyle.ValidateBold` を組み合わせて使います。判定内容は [`textstyle-spec.md`](textstyle-spec.md) を参照してください。

entry format 固有のルールとして、次を reject します。

- 水平線 `---`
- 本文全体の先頭（システムが anchor を連結する位置）の `HH:MM` のような時刻
- 本文全体の先頭（システムが anchor を連結する位置）の `- ` または `* ` の list marker

`---` は entry 同士の separator として予約しています。行頭の `---` を本文として扱うのは、`--- | ---` や `--- | :---: | ---: |` のような表の区切り行に限ります。行に `|` があり、各セルは前後のスペースとタブを除くと1個以上のハイフンと任意の両端のコロンだけで構成されます。末尾の `|` は省略できます。表のセル内にある `---` は従来どおり使用できます。

`--- note | draft` のように区切りに文字を追記した行はエラーになります。

区切りが欠けていると、前のメモを更新したときに後のメモまで消えるおそれがあります。`ParseEntries` と `ParsePostText` は、同じ entry の本文の2行目以降で、行頭に12桁の ID を持つメモ形式の anchor と半角スペースが続く場合にエラーを返します。表の区切り行を読み飛ばした後は、従来どおり後続行の先頭に anchor の開始タグだけがある場合もエラーになります。

メモの書式を例示する場合は、本文の1行目に置くか、行頭に `例 ` などの文字を入れてから anchor を書けます。本文の1行目には保存時にそのメモ自身の anchor が付くため、例示した anchor は行頭に来ません。

時刻表記と list marker はどちらも entry の先頭に anchor を連結する format の制約なので、検証対象は本文全体の先頭だけです。2 行目以降に時刻表記や list marker があっても reject しません。

validation でも parser と同様に CRLF、CR、LF をそれぞれ一つの改行とみなします。禁止される構造があれば具体的な validation error を返します。`ParsePostText` が受理した本文は元の改行を含めてそのまま保持します。

## タイトルの validation

scratchpad post のタイトルでは、次を reject します。

- `/`
- 全角 space
- Unicode の文字 (Letter) または十進数字 (Decimal Number) 以外の先頭文字。例えば、先頭の `・` や単独の結合濁点は使えません。文字に続く結合濁点やタイトルの途中の `・` は使えます。
- `.` と日本語の full stop
- ASCII または全角の `!` / `?`
- newline と carriage return

タイトルの文字種や固定の名称は利用側アプリケーションが決めます。esa-go は特定の team、カテゴリ prefix、記事名を既定値として持ちません。

## 入力型と parse 経路

本文とタイトルは、validation 済みの opaque な値型として扱います。

- `PostText` は `ParsePostText` の成功後にだけ生成できます。
- `PostTitle` は `ParsePostTitle` の成功後にだけ生成できます。
- raw string が必要な場合は、それぞれの `String()` を使います。
- zero value は unset を表し、`String()` は空文字列を返します。空入力を受理した成功値と混同してはいけません。
- `PostText` と `PostTitle` は比較可能な値型で、`==` 比較と map key に使えます。

`ParsePostText` は空文字列を reject し、本文 validation の全ての問題を
`*ValidationError` として返します。`ParsePostTitle` は空文字列と前後の空白を
reject した上で、タイトル validation を行います。parse 済みの値を下流で raw
string に戻して再検証することはしません。

タグと記事番号も、esa package の opaque な parse 済み型として扱います。

- `Tag` は `ParseTag` の成功後にだけ生成でき、空文字列と前後の空白を reject します。
- `PostNumber` は `ParsePostNumber` の成功後にだけ生成でき、正の整数だけを受理します。
- raw tag は `Tag.String()`、記事番号は `PostNumber.Int()` で取得します。
- いずれも opaque な比較可能な値型で、`==` 比較と map key に使えます。

これらの parser は空入力や不正入力を zero value に変換せず、型付き
validation error として返します。

## 文字数制限

現在の本文・タイトル validation の実装と仕様には、文字数の上限・下限を設けていません。長さ制限を追加する場合は、既存の validation と別の仕様変更として明示してください。

## anchor と entry URL

anchor は TimestampID を `id` 属性に使い、表示部分は TimestampID の
`HH:MM` 表現です。parser は `id` から TimestampID を取り出し、`href` の
fragment 値は検証しません。

post URL と TimestampID から entry URL を作る場合は、次のように fragment を追加します。

```text
post URL + "#" + TimestampID
```

post URL または TimestampID が空の場合、entry URL は空文字とします。URL を作る処理は、post URL に既存の query や fragment がある場合の扱いを利用側と API 仕様で明確にしてください。

## Error handling

呼び出し側が処理を分岐できるよう、失敗の種類を sentinel error または typed error で区別します。

- 入力不正: validation error
- TimestampID や本文 format の不正: parse error
- 指定された entry が存在しない: entry-not-found error
- collection の collision candidate を使い切った: collision error

error には対象と具体的な理由を含めます。error message の文字列比較を利用せず、`errors.Is` と `errors.As` を使って判定します。

post が存在しない、カテゴリが所有対象か、タグが allowlist に含まれるかといった API/workflow の失敗は、利用側アプリケーションが esa client と scratchpad core を組み合わせて扱います。

## Scope 外

次の機能は scratchpad の pure core および public module の共通仕様には含みません。

- 同一 TimestampID を跨いだ複数処理の競合制御
- cross-process concurrency
- esa revision を使った optimistic locking
- 日付の選択や日付文字列の利用側 policy
- 曜日やタグの policy
- team、カテゴリ prefix、記事名、許可タグなどのアプリ固有値
- 記事の作成・検索・更新を組み合わせた workflow
- protocol adapter や利用側の result schema

これらは利用側アプリケーションが、esa の role interface と scratchpad の pure logic を組み合わせて実装します。
