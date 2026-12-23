# f1

F1のレースを、ターミナルで振り返るCLIです。タイヤ戦略とペースから「なぜこの結果になったか」が分かります。

```console
$ f1 strategy monza          # 全員のタイヤ戦略
$ f1 pace VER NOR monza      # 2人のペース比較
$ f1 result                  # 最新レースの結果
$ f1 standings               # ランキング
$ f1 next                    # 次のレースの日程(日本時間)
```

```
Abu Dhabi Grand Prix 2026 - タイヤ戦略(58周)

  1 VER  S14..............M20----------------------S24..........................
  2 PIA  S34.......................................M24--------------------------
  3 ANT  S15...............M16-----------------S27..............................
```

文字はタイヤの種類、数字は周回数です。対応する端末ではタイヤの色で表示します。

## インストール

macOS、Linux、Windows(それぞれ amd64 / arm64)に対応しています。Go 1.26 以降があれば、次のコマンドで作れます。

```sh
go build -o f1 ./cmd/f1        # Windows では -o f1.exe
```

できた `f1` を、`PATH` の通ったフォルダに置いてください。

全OS向けの実行ファイルは `./scripts/build.sh 0.1.0` で `dist/` にまとめて作れます。使う側に Go は不要です。

実行ファイルには署名がありません。ダウンロードして使うと、初回に警告が出ることがあります。

- macOS: `xattr -d com.apple.quarantine f1` で解除できます。
- Windows: 「詳細情報」から「実行」を選びます。

## 使い方

GPは名前、開催地、サーキット、国、ラウンド番号で指定できます。省略すると、終わったレースのうち最新のものを使います。今年まだ開催されていないGPを指定すると、前年のレースを表示します。

| オプション | 内容 |
|---|---|
| `--year 2024` | シーズンを指定(`next` 以外) |
| `--json` | JSONで出力 |

- `strategy` と `pace` は2023年以降のレースだけに対応しています。`result` と `standings` は1950年から見られます。
- `pace` の平均には、1周目、ピット前後、SC・VSC・赤旗の周、赤旗後の再開周を含めません。
- 色を消すには、環境変数 `NO_COLOR` に何か値を設定します。

### 保存データ

取得したデータは次の場所に保存し、2回目からはすぐに表示します。フォルダごと消しても問題ありません。

| OS | 場所 |
|---|---|
| macOS | `~/Library/Caches/f1-cli` |
| Linux | `~/.cache/f1-cli`(または `$XDG_CACHE_HOME/f1-cli`) |
| Windows | `%LocalAppData%\f1-cli` |

## 開発

```sh
go test ./...                  # 通信せず、testdata/ の記録を使う
go run ./tools/fetchfixtures   # testdata/ を取り直す
```

## データについて

- 日程、結果、ランキング: [Jolpica](https://github.com/jolpica/jolpica-f1)
- 戦略、ペース: [OpenF1](https://openf1.org/)。データは [CC BY-NC-SA 4.0](https://creativecommons.org/licenses/by-nc-sa/4.0/) で、商用利用はできません。`testdata/` にある OpenF1 のデータも同じです。

OpenF1 はセッション中(開始30分前から終了30分後まで)の取得が有料です。その間は `strategy` と `pace` を使えないことがあります。

このツールは非公式のもので、Formula 1 とは関係ありません。
