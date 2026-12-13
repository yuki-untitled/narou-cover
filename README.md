# narou-cover

[narou.rb](https://github.com/whiteleaf7/narou) で集めた Web 小説に、表紙を付けるための Web アプリです。書籍版の書影を探して選ぶと、小説のフォルダに `cover.jpg` を置き、narou に変換し直してもらいます。

A small web app to add cover images to novels downloaded with narou.rb.

## できること

- **表紙が無い小説の一覧**を出す（表紙あり・すべても切り替えられる）
- **書籍版の書影を探す**。タイトルから `【書籍化＆コミカライズ】` `【Web版】` のような宣伝・注記を取り除き、作者名から `＠書籍発売中` などを取り除いてから探す。見つからなければ、作者名を外す・副題を外す、の順に探し直す
- **同じ作者の表紙を使う**。番外編・外伝に、本編の表紙をそのまま使える
- **画像の URL を貼り付ける**。ブラウザで見つけた書影の URL から取ってくる（インターネット上の画像だけ。LAN の中やサーバー自身は指せない）
- **手元の画像を使う**（JPEG・PNG・WebP・GIF）
- 選んだら `cover.jpg` として保存し（標準では大きさを変えず、元が JPEG ならそのままのデータで保存する。`COVER_MAX_HEIGHT` で縦の上限を決められる）、narou の Web UI の API で**変換し直す**
- **重複の一覧**。作者の名前の変更やタイトルの宣伝の書き換えで、同じ作品が別のフォルダに保存されているものを並べる

## 書影の検索先

| 検索先 | 設定 | 画像の大きさ |
|---|---|---|
| 国立国会図書館サーチ | 不要 | 小さい（約 200×285px） |
| Google Books | `GOOGLE_BOOKS_API_KEY` | **大きい**（Google が持っている原寸。例: 1758×2500）。キーが無いとすぐ制限される |

国立国会図書館の書影は小さいので、Kindle などで読むなら、大きい画像を「画像の URL を貼り付ける」か「手元の画像を使う」で選ぶのがおすすめです。

> 楽天ブックスの API は、2026 年に接続先と認証の方式が変わり（許可する Web サイトか固定 IP の登録も必要になった）、まだ対応していません。

## 動かし方（Docker）

narou.rb を Docker で動かしていて、narou の Web UI（`narou web`）が起動している前提です。

```sh
git clone https://github.com/yuki-untitled/narou-cover.git
cd narou-cover
cp .env.example .env    # NAROU_DIR などを書く
mkdir -p data           # 画面で変えた設定の置き場所（先に作らないと、Docker が root の持ち主で作ってしまう）
docker compose up -d --build
```

`http://127.0.0.1:8090/` を開きます。

| 環境変数 | 内容 | 標準 |
|---|---|---|
| `NAROU_DIR` | narou の作業フォルダ（`.narou` と `小説データ` がある場所）。**必須** | — |
| `NAROU_NETWORK` | narou のコンテナが入っている Docker のネットワーク | `narou_default` |
| `NAROU_URL` | そのネットワークの中での narou の Web UI の URL | `http://narou:33000` |
| `GOOGLE_BOOKS_API_KEY` | 任意。Google Books でも探す | — |
| `NDL_SEARCH` | 国立国会図書館サーチを使うかの最初の値（`off` で使わない）。画面の「設定」で変えられる | `on` |
| `COVER_MAX_HEIGHT` | 表紙の縦の上限（px）の最初の値。`0` なら縮めない。画面の「設定」で変えられる | `0` |

この 2 つは、画面の「設定」で変えると `data/settings.json` に保存され、そちらが優先されます。
| `UID` / `GID` | 動かすユーザー。narou と同じにする（表紙のファイルの持ち主になる） | `1000` |
| `HOST_BIND` / `HOST_PORT` | ホスト側で受け付けるアドレスとポート | `127.0.0.1` / `8090` |

**ログイン機能はありません。** narou の Web UI と同じく、LAN の中など、信頼できる場所でだけ使ってください。外から使うなら、リバースプロキシや VPN の後ろに置き、認証を付けてください。

## 仕組み

- 小説の一覧は `.narou/database.yaml` を読む（narou の Web UI の一覧 API は、フォルダ名を返さないため）。小説のフォルダは `小説データ/<サイト名>/<file_title>`（サブフォルダの設定にも対応）
- narou.rb は、小説のフォルダに `cover.jpg`・`cover.png`・`cover.jpeg` があると、変換のときにそれを表紙にする。このアプリは `cover.jpg` を書き、ほかの 2 つは消す
- 変換し直しは、narou の Web UI の `POST /api/convert` を呼ぶ（Docker のソケットは使わない）。narou の CSRF 対策に合わせて、`Referer` と `Origin` を narou 自身にして送る
- 候補の画像は、サーバーが取ってきて見せる（国立国会図書館の書影は `Referer` が要るため）。取ってくる先は、検索先のホストだけに限っている
- 貼り付けた URL は、名前を引いたあと、実際につなぐ相手の IP がインターネット上の先かを確かめてからつなぐ（LAN・ループバック・Tailscale の範囲などは断る）

## 開発

```sh
go test ./...
NAROU_ROOT=/path/to/narou NAROU_URL=http://127.0.0.1:33000 go run .
```

## ライセンス

[MIT](LICENSE)。同梱の [htmx](https://htmx.org/) は Zero-Clause BSD です。

書影の著作権は、出版社・著作者にあります。表紙を付けた EPUB は、自分で読むためだけに使ってください。
