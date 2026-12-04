文章详情的路由是 /api/posts/{id}。ServeMux 根据路径找到处理函数，Request 提供 ID，ResponseWriter 写回状态码、响应头和 JSON。三个示例足以区分路由、参数和数据层的问题。

| 请求 | 状态码 | 实际检查 |
| --- | --- | --- |
| /api/posts/1 | 200 | ID 合法，找到已发布的文章 |
| /api/posts/99 | 404 | 样例库没有这篇已发布的文章 |
| /api/posts/abc | 400 | 参数解析失败，还没查询数据库 |

下面的程序用一张内存表保存已发布文章，成功响应包含文章 ID 和标题。启动后，把表中的路径接在 `http://127.0.0.1:8081` 后面，再用浏览器逐个访问。

```go
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
)

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Print("写入 JSON 响应失败 ", err)
	}
}

func main() {
	published := map[int64]string{
		1: "你好，道三林随笔",
		2: "Go 原生 net/http 入门笔记",
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/posts/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "文章 ID 必须为正整数"})
			return
		}

		title, ok := published[id]
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "文章不存在"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "title": title})
	})
	log.Fatal(http.ListenAndServe("127.0.0.1:8081", mux))
}
```

`PathValue("id")` 从路由取出原始字符串，`strconv.ParseInt` 把它解析成十进制的 64 位整数。解析失败时先返回 400，合法 ID 在内存表中查不到时返回 404。三个分支都调用 `writeJSON`，依次设置 `Content-Type`、写入状态码、编码响应体。顺序很重要，直接写响应体会默认提交 200。

## 用矩阵理解后台状态的变化

文章有草稿、待审核、已发布三种状态。假设每周观察一次，以这三个状态为行和列，取一个用于练习的转移矩阵。每一行表示「当前状态给定时，下周落入各状态」的概率。

$$
T=\begin{bmatrix}
0.75 & 0.25 & 0\\
0.10 & 0.30 & 0.60\\
0.05 & 0 & 0.95
\end{bmatrix}
$$

例如第二行表示待审核稿件有 10% 的概率退回为草稿，30% 继续等待，60% 已发布。如果这一周三个状态分别有 20、10、0 篇，乘以矩阵后，下周期望分别是 16、8、6 篇。

```go
package main

import "fmt"

func main() {
	current := [3]float64{20, 10, 0}
	transition := [3][3]float64{
		{0.75, 0.25, 0},
		{0.10, 0.30, 0.60},
		{0.05, 0, 0.95},
	}
	var next [3]float64
	for from, count := range current {
		for to, chance := range transition[from] {
			next[to] += count * chance
		}
	}
	fmt.Println(next) // [16 8 6]
}
```

矩阵用来估算审核积压。单篇稿件能否发布要由服务端按身份判断。普通作者可以把自己的草稿提交审核。管理员发布之后，普通作者对原稿的更新和删除会被拒绝。调试时先检查返回的状态码，再用匿名请求确认公网能看到什么。
