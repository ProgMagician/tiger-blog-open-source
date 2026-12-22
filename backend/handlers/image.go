// Package handlers 图片上传相关接口处理
package handlers

import (
	"fmt"
	"io"
	"mime/multipart"
	"my-blog-go/config"
	"my-blog-go/middleware"
	"my-blog-go/response"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// UploadImage 上传图片：优先使用当前用户的七牛云配置；未配置时自动降级到本地存储。
// 表单字段：image（文件）、folder（子目录，可选，默认 images）。
func UploadImage(c *gin.Context) {
	// 从 JWT Token 获取当前登录用户
	_, exists := middleware.GetCurrentClient(c)
	if !exists {
		response.Failure(c, "未登录")
		return
	}

	// 获取上传的文件
	file, fileHeader, err := c.Request.FormFile("image")
	if err != nil {
		response.Failure(c, "获取上传文件失败: "+err.Error())
		return
	}
	defer file.Close()

	// 获取文件夹参数
	folder := c.PostForm("folder")
	if folder == "" {
		folder = "images"
	}

	// 所有图片统一保存到本地挂载目录（文件落在挂载卷 /app/uploads，由 nginx 直接提供访问）
	imageURL, err := saveImageLocal(file, fileHeader, folder)
	if err != nil {
		response.Failure(c, "本地上传失败: "+err.Error())
		return
	}
	response.Success(c, gin.H{"url": imageURL})
}

var unsafeChars = regexp.MustCompile(`[^A-Za-z0-9_-]`)
var extPattern = regexp.MustCompile(`^\.[A-Za-z0-9]{1,8}$`)

// saveImageLocal 将上传文件保存到本地挂载目录，返回可公开访问的 URL
func saveImageLocal(file multipart.File, fileHeader *multipart.FileHeader, folder string) (string, error) {
	folder = unsafeChars.ReplaceAllString(folder, "")
	if folder == "" {
		folder = "images"
	}

	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	if !extPattern.MatchString(ext) {
		ext = ".img"
	}

	name := strings.ReplaceAll(uuid.New().String(), "-", "") + ext
	dir := filepath.Join("/app/uploads", folder)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("创建目录失败: %v", err)
	}
	dstPath := filepath.Join(dir, name)
	dst, err := os.Create(dstPath)
	if err != nil {
		return "", fmt.Errorf("创建文件失败: %v", err)
	}
	defer dst.Close()
	if _, err := io.Copy(dst, file); err != nil {
		return "", fmt.Errorf("写入文件失败: %v", err)
	}

	base := strings.TrimRight(config.AppConfig.SiteURL, "/")
	return base + "/uploads/" + folder + "/" + name, nil
}
