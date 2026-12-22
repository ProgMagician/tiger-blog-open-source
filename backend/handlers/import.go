// Package handlers 链接导入文章接口
// 根据用户提供的博客文章 URL，服务端抓取网页正文并转换为 Markdown 返回，供后台编辑器导入。
// 正文中的图片会同步抓取并转存到本站 /uploads/imported/，避免外链失效或只留下 image.png 占位文本。
package handlers

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"mime"
	"my-blog-go/config"
	"my-blog-go/response"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// ImportArticleRequest 链接导入请求
type ImportArticleRequest struct {
	URL string `json:"url" binding:"required"`
}

// ImportArticleResult 导入结果
type ImportArticleResult struct {
	Title      string `json:"title"`      // 文章标题
	Content    string `json:"content"`    // Markdown 正文
	Source     string `json:"source"`     // 来源 URL
	Site       string `json:"site"`       // 站点域名
	ImageCount int    `json:"imageCount"` // 已转存到本站的图片数量
}

// importState 单次导入的状态，限制图片转存数量，避免长文章拖慢接口
type importState struct {
	images    int
	maxImages int
}

var importImageSeq uint64

var (
	importImageMIME = map[string]string{
		"image/png":  ".png",
		"image/jpeg": ".jpg",
		"image/jpg":  ".jpg",
		"image/gif":  ".gif",
		"image/webp": ".webp",
		"image/bmp":  ".bmp",
		"image/avif": ".avif",
	}
	importAllowedExt = map[string]bool{
		".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
		".webp": true, ".bmp": true, ".avif": true,
	}
	imageFilenamePattern = regexp.MustCompile(`(?i)^[^\n]{1,100}\.(png|jpe?g|gif|webp|bmp|avif|ico)$`)
)

// importBlockedNetwork 判断 host 是否为内网/回环地址，做基本 SSRF 防护
func importBlockedNetwork(host string) bool {
	h := strings.ToLower(host)
	if h == "localhost" || h == "localhost.localdomain" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	if ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() || ip.IsUnspecified()
	}
	return false
}

// ImportArticle 抓取博客链接并转换为 Markdown，同时转存正文图片
// POST /api/article/import  需要管理员登录
func ImportArticle(c *gin.Context) {
	var req ImportArticleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Failure(c, "请提供有效的博客链接")
		return
	}
	raw := strings.TrimSpace(req.URL)
	// 兼容用户直接粘贴不带协议的链接
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		response.Failure(c, "链接格式不正确，请粘贴完整的博客文章地址")
		return
	}
	hostname := u.Hostname()
	if importBlockedNetwork(hostname) {
		response.Failure(c, "出于安全考虑，不支持抓取内网或本机地址")
		return
	}

	// 构造请求：带常见浏览器 UA 提高抓取成功率
	reqHTTP, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		response.Failure(c, "链接无法访问")
		return
	}
	reqHTTP.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36")
	reqHTTP.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	reqHTTP.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := SharedHTTPClient.Do(reqHTTP)
	if err != nil {
		log.Printf("[ImportArticle] 抓取失败 %s: %v", u.String(), err)
		response.Failure(c, "抓取网页失败，请检查链接是否可访问（部分网站禁止程序抓取）")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		response.Failure(c, fmt.Sprintf("目标网站返回 %d，无法抓取内容", resp.StatusCode))
		return
	}

	// 处理字符编码：先读到内存，再用 charset 探测器按响应头/meta 统一转 UTF-8
	rawBytes, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20)) // 限制 8MB 防超大页面
	if err != nil {
		response.Failure(c, "读取网页内容失败")
		return
	}
	enc := detectCharset(resp.Header.Get("Content-Type"))
	var bodyBytes []byte
	reader, convErr := charset.NewReaderLabel(enc, bytes.NewReader(rawBytes))
	if convErr != nil {
		bodyBytes = rawBytes // 转换失败则按原样解析
	} else {
		converted, rdErr := io.ReadAll(reader)
		if rdErr != nil {
			bodyBytes = rawBytes
		} else {
			bodyBytes = converted
		}
	}

	doc, err := html.Parse(bytes.NewReader(bodyBytes))
	if err != nil {
		response.Failure(c, "解析网页内容失败")
		return
	}

	title := extractTitle(doc)
	contentNode := pickContentNode(doc)
	st := &importState{maxImages: 20}
	var buf bytes.Buffer
	renderMarkdown(&buf, contentNode, u, st)
	content := cleanMarkdown(buf.String())
	if strings.TrimSpace(content) == "" {
		response.Failure(c, "未能从该页面提取到正文（可能是动态渲染或需要登录的页面）")
		return
	}
	if strings.TrimSpace(title) == "" {
		title = "导入的文章"
	}
	log.Printf("[ImportArticle] %s 标题=%q 正文字数=%d 转存图片=%d", u.String(), title, len(content), st.images)

	response.Success(c, ImportArticleResult{
		Title:      strings.TrimSpace(title),
		Content:    content,
		Source:     u.String(),
		Site:       hostname,
		ImageCount: st.images,
	})
}

// detectCharset 从 Content-Type 中提取 charset
func detectCharset(contentType string) string {
	re := regexp.MustCompile(`(?i)charset\s*=\s*"?([^;\s"]+)`)
	m := re.FindStringSubmatch(contentType)
	if len(m) == 2 {
		return strings.ToLower(strings.Trim(m[1], `"'`))
	}
	return ""
}

// extractTitle 提取标题：优先 og:title / twitter:title，其次 <title>，再次 h1
func extractTitle(doc *html.Node) string {
	var titleTag, h1 string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if n.Data == "meta" {
				var prop, content string
				for _, a := range n.Attr {
					if a.Key == "property" || a.Key == "name" {
						prop = strings.ToLower(a.Val)
					}
					if a.Key == "content" {
						content = a.Val
					}
				}
				if (prop == "og:title" || prop == "twitter:title") && content != "" {
					titleTag = content
				}
			}
			if n.Data == "title" && titleTag == "" {
				titleTag = textContent(n)
			}
			if n.Data == "h1" && h1 == "" {
				h1 = textContent(n)
			}
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(doc)
	if titleTag != "" {
		return titleTag
	}
	return h1
}

// pickContentNode 选择正文容器：优先 article/main，其次常见 class/id 容器，最后 body
func pickContentNode(doc *html.Node) *html.Node {
	var article, main, fallback *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "article":
				if article == nil {
					article = n
				}
			case "main":
				if main == nil {
					main = n
				}
			case "body":
				fallback = n
			case "div", "section":
				if fallback == nil && looksLikeContent(n) {
					fallback = n
				}
			}
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	// body 要在遍历中优先记录，避免被普通 div 抢占，单独再取一次
	walk(doc)
	if article != nil {
		return article
	}
	if main != nil {
		return main
	}
	// 找到 body 作为兜底
	if fb := findByTag(doc, "body"); fb != nil {
		return fb
	}
	if fallback != nil {
		return fallback
	}
	return doc
}

func findByTag(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if got := findByTag(ch, tag); got != nil {
			return got
		}
	}
	return nil
}

// looksLikeContent 粗略判断 div 是否正文容器
func looksLikeContent(n *html.Node) bool {
	hint := ""
	for _, a := range n.Attr {
		if a.Key == "class" || a.Key == "id" {
			hint += " " + strings.ToLower(a.Val)
		}
	}
	for _, kw := range []string{"content", "article", "post", "entry", "detail", "main", "markdown", "body"} {
		if strings.Contains(hint, kw) {
			return true
		}
	}
	return false
}

// skipNode 是否跳过该节点（脚本/样式/导航等非正文）
func skipNode(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	switch n.Data {
	// noscript 里常藏懒加载 <img>，单独解析，不在此跳过
	case "script", "style", "nav", "header", "footer", "aside", "form", "button", "svg", "iframe":
		return true
	}
	cls := ""
	for _, a := range n.Attr {
		if a.Key == "class" || a.Key == "id" {
			cls += " " + strings.ToLower(a.Val)
		}
	}
	for _, kw := range []string{"comment", "related", "sidebar", "advert", "ads", "share", "footer", "header", "nav", "breadcrumb", "recommend", "copyright"} {
		if strings.Contains(cls, kw) {
			return true
		}
	}
	return false
}

// textContent 提取纯文本
func textContent(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(x *html.Node) {
		if x.Type == html.TextNode {
			b.WriteString(x.Data)
		}
		for ch := x.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(n)
	return strings.TrimSpace(b.String())
}

// renderMarkdown 把 HTML 子树渲染为 Markdown；图片同步转存到本站
func renderMarkdown(buf *bytes.Buffer, n *html.Node, base *url.URL, st *importState) {
	if n == nil {
		return
	}
	if skipNode(n) {
		return
	}
	switch n.Type {
	case html.TextNode:
		// 图片文件名（如 image.png）常作为 alt/figcaption 泄漏成裸文本，跳过避免占位符
		if imageFilenamePattern.MatchString(strings.TrimSpace(n.Data)) {
			return
		}
		buf.WriteString(n.Data)
		return
	case html.ElementNode:
		switch n.Data {
		case "h1", "h2", "h3", "h4", "h5", "h6":
			level := int(n.Data[1] - '0')
			buf.WriteString("\n\n" + strings.Repeat("#", level) + " ")
			renderChildren(buf, n, base, st)
			buf.WriteString("\n\n")
			return
		case "p", "section", "div":
			buf.WriteString("\n\n")
			renderChildren(buf, n, base, st)
			buf.WriteString("\n\n")
			return
		case "br":
			buf.WriteString("\n")
			return
		case "hr":
			buf.WriteString("\n\n---\n\n")
			return
		case "strong", "b":
			buf.WriteString("**")
			renderChildren(buf, n, base, st)
			buf.WriteString("**")
			return
		case "em", "i":
			buf.WriteString("*")
			renderChildren(buf, n, base, st)
			buf.WriteString("*")
			return
		case "code":
			buf.WriteString("`")
			renderChildren(buf, n, base, st)
			buf.WriteString("`")
			return
		case "pre":
			buf.WriteString("\n\n```\n")
			buf.WriteString(textContent(n))
			buf.WriteString("\n```\n\n")
			return
		case "blockquote":
			buf.WriteString("\n\n")
			inner := textContent(n)
			for _, line := range strings.Split(inner, "\n") {
				buf.WriteString("> " + line + "\n")
			}
			buf.WriteString("\n")
			return
		case "ul", "ol":
			buf.WriteString("\n")
			idx := 0
			for li := n.FirstChild; li != nil; li = li.NextSibling {
				if li.Type != html.ElementNode || li.Data != "li" {
					continue
				}
				idx++
				prefix := "- "
				if n.Data == "ol" {
					prefix = fmt.Sprintf("%d. ", idx)
				}
				buf.WriteString(prefix + strings.TrimSpace(textContent(li)) + "\n")
			}
			buf.WriteString("\n")
			return
		case "a":
			// 图片外层链接：只输出图片，避免生成 [![alt](img)](href) 造成嵌套错乱
			if textContent(n) == "" && findFirstImg(n) != nil {
				renderChildren(buf, n, base, st)
				return
			}
			href := attrValue(n, "href")
			if absolute := resolveURL(base, href); absolute != "" {
				buf.WriteString("[")
				renderChildren(buf, n, base, st)
				buf.WriteString("](" + absolute + ")")
			} else {
				renderChildren(buf, n, base, st)
			}
			return
		case "img":
			renderImage(buf, n, base, st)
			return
		case "noscript":
			// 部分站点把懒加载图片放在 <noscript> 里（内容是转义后的 HTML 字符串）
			var raw bytes.Buffer
			for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
				_ = html.Render(&raw, ch)
			}
			s := raw.String()
			if !strings.Contains(strings.ToLower(s), "<img") {
				return
			}
			frag, err := html.Parse(bytes.NewReader([]byte("<html><body>" + s + "</body></html>")))
			if err == nil {
				if fb := findByTag(frag, "body"); fb != nil {
					renderChildren(buf, fb, base, st)
				}
			}
			return
		}
	}
	renderChildren(buf, n, base, st)
}

func renderChildren(buf *bytes.Buffer, n *html.Node, base *url.URL, st *importState) {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		renderMarkdown(buf, ch, base, st)
	}
}

func findFirstImg(n *html.Node) *html.Node {
	if n.Type == html.ElementNode && n.Data == "img" {
		return n
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if got := findFirstImg(ch); got != nil {
			return got
		}
	}
	return nil
}

// renderImage 处理 <img>：兼容懒加载属性，抓取图片保存到本地并输出 Markdown 图片语法
func renderImage(buf *bytes.Buffer, n *html.Node, base *url.URL, st *importState) {
	var finalURL string
	for _, candidate := range imageCandidateURLs(n) {
		abs := resolveURL(base, candidate)
		if abs == "" {
			continue
		}
		finalURL = importSaveRemoteImage(abs, base.String(), st)
		if finalURL != "" {
			break
		}
	}
	if finalURL == "" {
		return
	}
	alt := sanitizeAlt(attrValue(n, "alt"))
	buf.WriteString("\n\n![" + alt + "](" + finalURL + ")\n\n")
}

// imageCandidateURLs 按优先级收集图片地址：常见懒加载属性优先，src 兜底，srcset 取最大图
func imageCandidateURLs(n *html.Node) []string {
	out := []string{}
	seen := map[string]bool{}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			return
		}
		seen[v] = true
		out = append(out, v)
	}
	// 简书等站点使用 data-original-src 存放真实图片地址，需优先于 src（src 常为 data: 占位图）
	for _, key := range []string{"data-original-src", "data-src-original", "data-original", "data-src", "data-lazy-src", "data-echo", "data-url", "src", "data-srcset", "srcset"} {
		v := attrValue(n, key)
		if strings.Contains(key, "srcset") {
			add(srcsetURL(v))
		} else {
			add(v)
		}
	}
	return out
}

// srcsetURL 取 srcset 中最后一个（通常尺寸最大）图片地址
func srcsetURL(s string) string {
	last := ""
	for _, part := range strings.Split(s, ",") {
		fields := strings.Fields(strings.TrimSpace(part))
		if len(fields) > 0 {
			last = fields[0]
		}
	}
	return last
}

// importSaveRemoteImage 下载远程图片并保存到本站 uploads；失败时退回原始外链
func importSaveRemoteImage(abs, referer string, st *importState) string {
	if st.images >= st.maxImages {
		return abs
	}
	u, err := url.Parse(abs)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || importBlockedNetwork(u.Hostname()) {
		return abs
	}

	req, err := http.NewRequest(http.MethodGet, abs, nil)
	if err != nil {
		return abs
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36")
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := SharedHTTPClient.Do(req)
	if err != nil {
		log.Printf("[ImportArticle] 图片下载失败 %s: %v", abs, err)
		return abs
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return abs
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 12<<20)) // 单图上限 12MB
	if err != nil || len(data) == 0 {
		return abs
	}
	ext := sniffImageExt(data, resp.Header.Get("Content-Type"), u.Path)
	if ext == "" {
		return abs
	}

	dir := filepath.Join("/app/uploads", "imported")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return abs
	}
	name := fmt.Sprintf("%d-%d%s", time.Now().UnixNano(), atomic.AddUint64(&importImageSeq, 1), ext)
	if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
		log.Printf("[ImportArticle] 图片写入失败 %s: %v", name, err)
		return abs
	}
	st.images++
	base := strings.TrimRight(config.AppConfig.SiteURL, "/")
	return base + "/uploads/imported/" + name
}

// sniffImageExt 通过文件头识别真实图片类型，避免把 HTML/脚本误存为图片
func sniffImageExt(data []byte, contentType, pathName string) string {
	switch {
	case len(data) > 8 && bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return ".png"
	case len(data) > 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return ".jpg"
	case len(data) > 6 && (bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a"))):
		return ".gif"
	case len(data) > 12 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return ".webp"
	case len(data) > 2 && bytes.HasPrefix(data, []byte("BM")):
		return ".bmp"
	case len(data) > 16 && bytes.Equal(data[4:8], []byte("ftyp")) &&
		(bytes.Contains(data[8:16], []byte("avif")) || bytes.Contains(data[8:16], []byte("avis"))):
		return ".avif"
	}
	if !strings.HasPrefix(strings.ToLower(contentType), "image/") {
		return ""
	}
	if ext := strings.ToLower(filepath.Ext(pathName)); importAllowedExt[ext] {
		return ext
	}
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ""
	}
	return importImageMIME[strings.ToLower(mt)]
}

func sanitizeAlt(s string) string {
	r := strings.NewReplacer("[", "", "]", "", "(", "", ")", "", "\n", " ", "\r", " ")
	s = strings.TrimSpace(r.Replace(s))
	if s == "" {
		return "图片"
	}
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

func attrValue(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.ToLower(a.Key) == key {
			return a.Val
		}
	}
	return ""
}

// resolveURL 相对链接转绝对链接
func resolveURL(base *url.URL, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.HasPrefix(ref, "javascript:") || strings.HasPrefix(ref, "data:") {
		return ""
	}
	if strings.HasPrefix(ref, "//") && base != nil {
		return base.Scheme + ":" + ref
	}
	ru, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	if base != nil {
		return base.ResolveReference(ru).String()
	}
	if ru.IsAbs() {
		return ru.String()
	}
	return ""
}

// cleanMarkdown 清理多余空白与转义
func cleanMarkdown(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\u00a0", " ")
	reBlank := regexp.MustCompile(`\n{3,}`)
	s = reBlank.ReplaceAllString(s, "\n\n")
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, strings.TrimRight(line, " \t"))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
