package handlers

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"my-blog-go/config"
	"my-blog-go/middleware"
	"my-blog-go/response"
	"strings"
	"time"
	"unicode/utf8"
)

type prefs struct {
	Notice  string
	ICP     string
	Name    string
	Intro   string
	NoMusic bool
	NoPet   bool
}

func preference() prefs {
	p := prefs{Notice: "云原生与 Linux 运维笔记", ICP: "冀ICP备2026057847号-1", Name: "小虎", Intro: "云平台运维 · 容器与自动化"}
	var txt string
	config.DB.Raw("SELECT prefs FROM tiger_setting WHERE id=1").Scan(&txt)
	if txt != "" {
		json.Unmarshal([]byte(txt), &p)
	}
	return p
}
func PublicPrefs(c *gin.Context) { response.Success(c, preference()) }
func event(user uint, name string) {
	config.DB.Exec("INSERT INTO tiger_event(actor,action) VALUES(?,?)", user, name)
}
func TigerAudit(c *gin.Context) {
	c.Next()
	if u, ok := middleware.GetCurrentClient(c); ok && c.Request.Method == "POST" {
		path := c.FullPath()
		for _, s := range []string{"save", "update", "change", "delete", "upload", "import", "add", "remove"} {
			if strings.Contains(strings.ToLower(path), s) {
				event(u.UserID, "请求 "+path)
				break
			}
		}
	}
}
func Workbench(c *gin.Context) {
	u, ok := middleware.GetCurrentClient(c)
	if !ok {
		response.Forbidden(c, "需要管理员权限")
		return
	}
	var r struct {
		Op, Kind, Title, Body, Search, Status string
		ID, Rev, Page                         uint
		IDs                                   []uint
		Prefs                                 prefs
	}
	if c.ShouldBindJSON(&r) != nil {
		response.Failure(c, "请求格式错误")
		return
	}
	db := config.DB
	fail := func() { response.Failure(c, "未能完成操作，请刷新后重试") }
	list := func(sql string, args ...interface{}) {
		rows := []map[string]interface{}{}
		if db.Raw(sql, args...).Scan(&rows).Error != nil {
			fail()
			return
		}
		response.Success(c, rows)
	}
	write := func(t *gorm.DB, msg string) {
		if t.Error != nil || t.RowsAffected == 0 {
			fail()
			return
		}
		event(u.UserID, msg)
		response.SuccessMessage(c, msg)
	}
	switch r.Op {
	case "overview":
		var data map[string]interface{}
		if db.Raw("SELECT (SELECT count(*) FROM article WHERE deleted=0) posts,(SELECT count(*) FROM tree_hole WHERE reviewed=0) pending,(SELECT count(*) FROM comment) comments,(SELECT count(*) FROM tiger_note WHERE owner=? AND kind='草稿' AND archived=0) drafts,(SELECT count(*) FROM article WHERE deleted=1) trash", u.UserID).Scan(&data).Error != nil {
			fail()
			return
		}
		data["hours"] = int(time.Since(startTime).Hours())
		response.Success(c, data)
	case "inbox":
		tx := db.Table("tree_hole")
		if r.Search != "" {
			tx = tx.Where("INSTR(message,?)>0 OR INSTR(username,?)>0", r.Search, r.Search)
		}
		switch r.Status {
		case "公开":
			tx = tx.Where("hidden=0")
		case "已隐藏":
			tx = tx.Where("hidden=1")
		case "未读":
			tx = tx.Where("reviewed=0")
		}
		var total int64
		rows := []map[string]interface{}{}
		if r.Page > 100000 || tx.Count(&total).Error != nil || tx.Select("id,username,message,hidden,reviewed,create_time").Order("id desc").Offset(int(r.Page)*20).Limit(20).Find(&rows).Error != nil {
			fail()
			return
		}
		response.Success(c, gin.H{"list": rows, "total": total})
	case "隐藏", "公开", "已读", "未读":
		if len(r.IDs) < 1 || len(r.IDs) > 20 {
			fail()
			return
		}
		changes := map[string]interface{}{"hidden": r.Op == "隐藏"}
		if r.Op == "已读" || r.Op == "未读" {
			changes = map[string]interface{}{"reviewed": r.Op == "已读"}
		}
		if db.Table("tree_hole").Where("id IN ?", r.IDs).Updates(changes).Error != nil {
			fail()
			return
		}
		ids, _ := json.Marshal(r.IDs)
		event(u.UserID, "留言 "+r.Op+" "+string(ids))
		response.SuccessMessage(c, "已更新")
	case "trash":
		list("SELECT id,article_title title,update_time updated FROM article WHERE deleted=1 ORDER BY update_time DESC")
	case "restore":
		write(db.Table("article").Where("id=? AND deleted=1", r.ID).Updates(map[string]interface{}{"deleted": 0, "view_status": 0}), "文章已恢复为不可见")
	case "versions":
		list("SELECT id,title,created updated FROM tiger_version WHERE article_id=? ORDER BY id DESC LIMIT 50", r.ID)
	case "version":
		list("SELECT title,body FROM tiger_version WHERE id=?", r.ID)
	case "notes":
		list("SELECT id,title,kind,rev,updated,archived FROM tiger_note WHERE owner=? ORDER BY updated DESC,id DESC", u.UserID)
	case "note":
		list("SELECT id,title,kind,rev,body FROM tiger_note WHERE owner=? AND id=?", u.UserID, r.ID)
	case "archive", "unarchive":
		write(db.Table("tiger_note").Where("owner=? AND id=?", u.UserID, r.ID).Update("archived", r.Op == "archive"), "笔记状态已更新")
	case "saveNote":
		if !strings.Contains("|草稿|命令|故障|笔记|部署|网络|", "|"+r.Kind+"|") || r.Kind == "" || strings.Contains(r.Kind, "|") || utf8.RuneCountInString(r.Title) > 200 || len(r.Body) > 2000000 {
			response.Failure(c, "检查标题和正文长度")
			return
		}
		var n struct {
			ID                uint
			Owner             uint
			Kind, Title, Body string
		}
		n.Owner = u.UserID
		n.Title = r.Title
		n.Body = r.Body
		n.Kind = r.Kind
		if r.ID == 0 {
			if db.Table("tiger_note").Create(&n).Error != nil {
				fail()
				return
			}
			r.ID = n.ID
			r.Rev = 0
			event(u.UserID, "创建"+r.Kind)
		} else {
			t := db.Exec("UPDATE tiger_note SET title=?,body=?,kind=?,rev=rev+1 WHERE id=? AND owner=? AND rev=? AND archived=0", r.Title, r.Body, r.Kind, r.ID, u.UserID, r.Rev)
			if t.Error != nil || t.RowsAffected != 1 {
				response.Failure(c, "版本已变化，请另存副本")
				return
			}
		}
		response.Success(c, gin.H{"id": r.ID, "rev": r.Rev + 1})
	case "events":
		if u.UserType != 0 {
			response.Forbidden(c, "仅站长可查")
			return
		}
		list("SELECT actor,action,created FROM tiger_event ORDER BY id DESC LIMIT 100")
	case "prefs":
		response.Success(c, preference())
	case "savePrefs":
		if u.UserType != 0 {
			response.Forbidden(c, "仅站长可改")
			return
		}
		if strings.TrimSpace(r.Prefs.ICP) == "" || strings.TrimSpace(r.Prefs.Name) == "" {
			response.Failure(c, "请填写备案号和昵称")
			return
		}
		b, _ := json.Marshal(r.Prefs)
		if len(b) > 4096 {
			fail()
			return
		}
		if db.Exec("INSERT INTO tiger_setting(id,prefs) VALUES(1,?) ON DUPLICATE KEY UPDATE prefs=VALUES(prefs)", string(b)).Error != nil {
			fail()
			return
		}
		event(u.UserID, "保存前台设置")
		response.SuccessMessage(c, "保存成功")
	default:
		fail()
	}
}
