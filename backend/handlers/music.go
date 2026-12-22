// Package handlers 自定义音乐歌单管理：上传本地音频 / 添加在线链接 / 列表 / 删除。
// 歌单元数据以 JSON 文件持久化在挂载卷 /app/uploads/music/playlist.json，
// 音频文件存 /app/uploads/music/files/，由 nginx 的 ^~ /uploads/ 直接对外提供。
package handlers

import (
	"encoding/json"
	"io"
	"my-blog-go/middleware"
	"my-blog-go/response"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const musicDir = "/app/uploads/music"
const musicFilesDir = musicDir + "/files"
const playlistFile = musicDir + "/playlist.json"

var musicMu sync.Mutex

// MusicItem 与 APlayer audio 结构兼容
type MusicItem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Author string `json:"author"`
	URL    string `json:"url"`
	Pic    string `json:"pic"`
	Lrc    string `json:"lrc"`
	Source string `json:"source"` // local / online
	Added  string `json:"added"`
}

func loadPlaylist() []MusicItem {
	data, err := os.ReadFile(playlistFile)
	if err != nil {
		return []MusicItem{}
	}
	var list []MusicItem
	if err := json.Unmarshal(data, &list); err != nil {
		return []MusicItem{}
	}
	if list == nil {
		list = []MusicItem{}
	}
	return list
}

func savePlaylist(list []MusicItem) error {
	if err := os.MkdirAll(musicDir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := playlistFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, playlistFile)
}

// ListMusic 公开：返回自定义歌单
func ListMusic(c *gin.Context) {
	musicMu.Lock()
	list := loadPlaylist()
	musicMu.Unlock()
	response.Success(c, gin.H{"list": list})
}

var audioExtPattern = regexp.MustCompile(`^\.(mp3|m4a|aac|wav|ogg|flac|webm|mp4)$`)
var unsafeMusicChars = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// UploadMusic 登录：上传本地音频文件
func UploadMusic(c *gin.Context) {
	if _, ok := middleware.GetCurrentClient(c); !ok {
		response.Failure(c, "未登录")
		return
	}
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		response.Failure(c, "获取上传文件失败: "+err.Error())
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	if !audioExtPattern.MatchString(ext) {
		response.Failure(c, "不支持的音频格式（允许 mp3/m4a/aac/wav/ogg/flac/webm）")
		return
	}
	if header.Size > 300*1024*1024 {
		response.Failure(c, "文件过大（上限 300MB）")
		return
	}
	if err := os.MkdirAll(musicFilesDir, 0755); err != nil {
		response.Failure(c, "创建目录失败: "+err.Error())
		return
	}
	name := strings.ReplaceAll(uuid.New().String(), "-", "") + ext
	dst := filepath.Join(musicFilesDir, name)
	f, err := os.Create(dst)
	if err != nil {
		response.Failure(c, "创建文件失败: "+err.Error())
		return
	}
	if _, err := io.Copy(f, file); err != nil {
		f.Close()
		response.Failure(c, "写入文件失败: "+err.Error())
		return
	}
	f.Close()

	title := strings.TrimSpace(c.PostForm("title"))
	if title == "" {
		title = strings.TrimSuffix(header.Filename, filepath.Ext(header.Filename))
	}
	author := strings.TrimSpace(c.PostForm("author"))
	if author == "" {
		author = "本地上传"
	}
	item := MusicItem{
		ID:     strings.ReplaceAll(uuid.New().String(), "-", ""),
		Title:  title,
		Author: author,
		URL:    "/uploads/music/files/" + name,
		Source: "local",
		Added:  time.Now().Format("2006-01-02 15:04:05"),
	}

	musicMu.Lock()
	list := loadPlaylist()
	list = append([]MusicItem{item}, list...)
	err = savePlaylist(list)
	musicMu.Unlock()
	if err != nil {
		response.Failure(c, "保存歌单失败: "+err.Error())
		return
	}
	response.Success(c, gin.H{"item": item})
}

// AddMusic 登录：添加在线音乐链接
func AddMusic(c *gin.Context) {
	if _, ok := middleware.GetCurrentClient(c); !ok {
		response.Failure(c, "未登录")
		return
	}
	// 一次性读取参数：优先 JSON，其次表单（避免重复 ShouldBindJSON 导致 body 被消费）
	var body struct {
		URL    string `json:"url"`
		Title  string `json:"title"`
		Author string `json:"author"`
		Pic    string `json:"pic"`
	}
	_ = c.ShouldBindJSON(&body)
	rawURL := strings.TrimSpace(body.URL)
	title := strings.TrimSpace(body.Title)
	author := strings.TrimSpace(body.Author)
	pic := strings.TrimSpace(body.Pic)
	if rawURL == "" {
		rawURL = strings.TrimSpace(c.PostForm("url"))
	}
	if title == "" {
		title = strings.TrimSpace(c.PostForm("title"))
	}
	if author == "" {
		author = strings.TrimSpace(c.PostForm("author"))
	}
	if pic == "" {
		pic = strings.TrimSpace(c.PostForm("pic"))
	}
	if rawURL == "" {
		response.Failure(c, "音乐链接不能为空")
		return
	}
	if !isPlayableURL(rawURL) {
		response.Failure(c, "链接必须是 http/https 或以 /uploads/ 开头")
		return
	}
	if title == "" {
		title = "在线音乐"
	}
	if author == "" {
		author = "未知"
	}
	item := MusicItem{
		ID:     strings.ReplaceAll(uuid.New().String(), "-", ""),
		Title:  title,
		Author: author,
		URL:    rawURL,
		Pic:    pic,
		Source: "online",
		Added:  time.Now().Format("2006-01-02 15:04:05"),
	}
	musicMu.Lock()
	list := loadPlaylist()
	list = append([]MusicItem{item}, list...)
	err := savePlaylist(list)
	musicMu.Unlock()
	if err != nil {
		response.Failure(c, "保存歌单失败: "+err.Error())
		return
	}
	response.Success(c, gin.H{"item": item})
}

func isPlayableURL(u string) bool {
	ul := strings.ToLower(u)
	return strings.HasPrefix(ul, "http://") || strings.HasPrefix(ul, "https://") || strings.HasPrefix(ul, "/uploads/")
}

// DeleteMusic 登录：删除一首（本地文件一并删除）
func DeleteMusic(c *gin.Context) {
	if _, ok := middleware.GetCurrentClient(c); !ok {
		response.Failure(c, "未登录")
		return
	}
	id := strings.TrimSpace(c.PostForm("id"))
	if id == "" {
		var body struct {
			ID string `json:"id"`
		}
		_ = c.ShouldBindJSON(&body)
		id = strings.TrimSpace(body.ID)
	}
	if id == "" {
		response.Failure(c, "id 不能为空")
		return
	}
	musicMu.Lock()
	list := loadPlaylist()
	kept := make([]MusicItem, 0, len(list))
	var removed *MusicItem
	for _, it := range list {
		if it.ID == id {
			cp := it
			removed = &cp
			continue
		}
		kept = append(kept, it)
	}
	err := savePlaylist(kept)
	musicMu.Unlock()
	if err != nil {
		response.Failure(c, "保存歌单失败: "+err.Error())
		return
	}
	if removed != nil && removed.Source == "local" && strings.HasPrefix(removed.URL, "/uploads/music/files/") {
		safe := unsafeMusicChars.ReplaceAllString(filepath.Base(removed.URL), "")
		_ = os.Remove(filepath.Join(musicFilesDir, safe))
	}
	response.SuccessMessage(c, "已删除")
}
