// Package handlers 图书馆：公开列表/详情 + 管理员增删改。
// 阅读进度/书架/笔记属纯前端 localStorage，不入库。
package handlers

import (
	"fmt"
	"io"
	"my-blog-go/config"
	"my-blog-go/response"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// booksDir 图书附件（PDF 等）存放目录，与 web 容器共享挂载卷 /app/uploads，nginx 通过 /uploads/ 对外提供
const booksDir = "/app/uploads/books"

// Book 图书实体（正文按 "\n## " 切章节，前端生成目录）
type Book struct {
	ID          uint   `gorm:"primaryKey;column:id" json:"id"`
	Title       string `gorm:"column:title;size:128" json:"title"`
	Author      string `gorm:"column:author;size:128" json:"author"`
	Cover       string `gorm:"column:cover;size:512" json:"cover"`
	Category    string `gorm:"column:category;size:64" json:"category"`
	Description string `gorm:"column:description;type:text" json:"description"`
	Content     string `gorm:"column:content;type:longtext" json:"content"`
	FileURL     string `gorm:"column:file_url;size:512" json:"fileUrl"` // PDF 附件地址（/uploads/books/xxx.pdf）
	Status      int    `gorm:"column:status;default:1" json:"status"`
	SortOrder   int    `gorm:"column:sort_order;default:0" json:"sortOrder"`
	CreatedAt   string `gorm:"column:created_at;size:32" json:"createdAt"`
}

func (Book) TableName() string { return "book" }

// BookWriteRequest 新增/编辑请求
type BookWriteRequest struct {
	ID          *uint  `json:"id"`
	Title       string `json:"title" binding:"required"`
	Author      string `json:"author"`
	Cover       string `json:"cover"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Content     string `json:"content"`
	FileURL     string `json:"fileUrl"`
	Status      *int   `json:"status"`
	SortOrder   *int   `json:"sortOrder"`
}

// ListBooks 公开：图书列表（不含正文，减小体积）
func ListBooks(c *gin.Context) {
	var list []Book
	err := config.DB.Select("id", "title", "author", "cover", "category", "description", "file_url", "status", "sort_order", "created_at").
		Where("status = 1").Order("sort_order asc, id desc").Find(&list).Error
	if err != nil {
		response.Failure(c, "获取图书列表失败")
		return
	}
	if list == nil {
		list = []Book{}
	}
	response.Success(c, gin.H{"list": list})
}

// GetBook 公开：图书详情（含正文）
func GetBook(c *gin.Context) {
	id := c.PostForm("id")
	if id == "" {
		var b struct {
			ID interface{} `json:"id"`
		}
		_ = c.ShouldBindJSON(&b)
		switch v := b.ID.(type) {
		case float64:
			id = strconv.FormatInt(int64(v), 10)
		case string:
			id = v
		default:
			id = ""
		}
	}
	nid, err := strconv.ParseUint(strings.TrimSpace(id), 10, 64)
	if err != nil || nid == 0 {
		response.Failure(c, "图书 ID 无效")
		return
	}
	var book Book
	if err := config.DB.Where("id = ? AND status = 1", nid).First(&book).Error; err != nil {
		response.Failure(c, "图书不存在或已下架")
		return
	}
	response.Success(c, gin.H{"book": book})
}

// SaveOrUpdateBook 管理员：新增或编辑图书
func SaveOrUpdateBook(c *gin.Context) {
	var req BookWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Failure(c, "参数错误: "+err.Error())
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		response.Failure(c, "书名不能为空")
		return
	}
	status := 1
	if req.Status != nil {
		status = *req.Status
	}
	sortOrder := 0
	if req.SortOrder != nil {
		sortOrder = *req.SortOrder
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	data := Book{
		Title: title, Author: strings.TrimSpace(req.Author), Cover: strings.TrimSpace(req.Cover),
		Category: strings.TrimSpace(req.Category), Description: req.Description,
		Content: req.Content, FileURL: strings.TrimSpace(req.FileURL), Status: status, SortOrder: sortOrder,
	}
	if req.ID != nil && *req.ID > 0 {
		if err := config.DB.Model(&Book{}).Where("id = ?", *req.ID).Updates(map[string]interface{}{
			"title": data.Title, "author": data.Author, "cover": data.Cover,
			"category": data.Category, "description": data.Description, "content": data.Content,
			"file_url": data.FileURL, "status": data.Status, "sort_order": data.SortOrder,
		}).Error; err != nil {
			response.Failure(c, "更新失败")
			return
		}
		response.SuccessMessage(c, "更新成功")
		return
	}
	data.CreatedAt = now
	if err := config.DB.Create(&data).Error; err != nil {
		response.Failure(c, "保存失败")
		return
	}
	response.Success(c, gin.H{"id": data.ID})
}

// DeleteBook 管理员：删除图书
func DeleteBook(c *gin.Context) {
	var b struct {
		ID uint `json:"id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&b); err != nil {
		response.Failure(c, "参数错误")
		return
	}
	if err := config.DB.Where("id = ?", b.ID).Delete(&Book{}).Error; err != nil {
		response.Failure(c, "删除失败")
		return
	}
	response.SuccessMessage(c, "删除成功")
}

// UploadBookFile 管理员：上传图书附件（PDF），返回可公开访问的 URL。
// 文件落在 /app/uploads/books/，由 nginx 的 ^~ /uploads/ 直接对外提供（支持 Range 请求，浏览器可在线翻页）。
func UploadBookFile(c *gin.Context) {
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		response.Failure(c, "未收到文件: "+err.Error())
		return
	}
	defer file.Close()

	// 只允许 PDF，且限制 250MB（nginx client_max_body_size 300m）
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext != ".pdf" {
		response.Failure(c, "仅支持 PDF 文件")
		return
	}
	if header.Size > 250<<20 {
		response.Failure(c, "文件不能超过 250MB")
		return
	}
	if err := os.MkdirAll(booksDir, 0755); err != nil {
		response.Failure(c, "创建目录失败: "+err.Error())
		return
	}
	name := fmt.Sprintf("book_%d_%d%s", time.Now().UnixNano(), header.Size, ext)
	dst := filepath.Join(booksDir, name)
	out, err := os.Create(dst)
	if err != nil {
		response.Failure(c, "创建文件失败: "+err.Error())
		return
	}
	defer out.Close()
	// 直接用 io.Copy 流式落盘，避免大文件整体读入内存
	if _, err := io.Copy(out, file); err != nil {
		os.Remove(dst)
		response.Failure(c, "保存文件失败: "+err.Error())
		return
	}
	response.Success(c, gin.H{
		"url":  "/uploads/books/" + name,
		"size": header.Size,
	})
}
