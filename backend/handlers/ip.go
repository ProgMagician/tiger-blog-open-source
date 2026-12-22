// Package handlers IP相关接口处理
package handlers

import (
	"encoding/json"
	"fmt"
	"log"
	"my-blog-go/config"
	"my-blog-go/models"
	"my-blog-go/response"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// ==================== 请求结构体 ====================

// RecordIPRequest 记录IP请求
type RecordIPRequest struct {
	Province string `json:"province"` // 省份
	City     string `json:"city"`     // 城市
}

// ProvinceData 省份数据结构
type ProvinceData struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// WeatherCityRequest 城市天气查询请求
type WeatherCityRequest struct {
	City string `json:"city"` // 城市名，留空时默认东莞
}

// ==================== 接口处理函数 ====================

// GetIP 获取客户端IP
// @Summary 获取客户端IP
// @Description 返回请求客户端的IP地址
func GetIP(c *gin.Context) {
	ip := GetClientIP(c)
	response.Success(c, gin.H{"ip": ip})
}

// GetIPLocation 获取城市定位和天气信息
// @Summary 获取城市定位和天气
// @Description 根据城市名（body: {"city":"东莞"}，留空默认东莞）返回位置与4天天气
func GetIPLocation(c *gin.Context) {
	var req WeatherCityRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		req.City = ""
	}
	city := strings.TrimSpace(req.City)
	if city == "" {
		city = DefaultWeatherCity
	}
	result := getWeatherFromOpenMeteo(city)
	response.Success(c, result)
}

// ==================== 天气数据源（Open-Meteo，免密钥） ====================

// DefaultWeatherCity 默认天气城市
const DefaultWeatherCity = "东莞"

// cityCoords 内置城市坐标表：城市 -> {纬度, 经度, 省份}
var cityCoords = map[string][3]string{
	"东莞":  {"23.0207", "113.7518", "广东省"},
	"广州":  {"23.1291", "113.2644", "广东省"},
	"深圳":  {"22.5431", "114.0579", "广东省"},
	"佛山":  {"23.0218", "113.1219", "广东省"},
	"珠海":  {"22.2710", "113.5767", "广东省"},
	"惠州":  {"23.1115", "114.4162", "广东省"},
	"中山":  {"22.5176", "113.3929", "广东省"},
	"江门":  {"22.5789", "113.0815", "广东省"},
	"汕头":  {"23.3540", "116.6820", "广东省"},
	"湛江":  {"21.2707", "110.3594", "广东省"},
	"北京":  {"39.9042", "116.4074", "北京市"},
	"上海":  {"31.2304", "121.4737", "上海市"},
	"天津":  {"39.3434", "117.3616", "天津市"},
	"重庆":  {"29.5630", "106.5516", "重庆市"},
	"杭州":  {"30.2741", "120.1551", "浙江省"},
	"南京":  {"32.0603", "118.7969", "江苏省"},
	"武汉":  {"30.5928", "114.3055", "湖北省"},
	"成都":  {"30.5728", "104.0668", "四川省"},
	"西安":  {"34.3416", "108.9398", "陕西省"},
	"长沙":  {"28.2282", "112.9388", "湖南省"},
	"郑州":  {"34.7466", "113.6254", "河南省"},
	"青岛":  {"36.0671", "120.3826", "山东省"},
	"厦门":  {"24.4798", "118.0894", "福建省"},
	"昆明":  {"25.0389", "102.7183", "云南省"},
	"哈尔滨": {"45.8038", "126.5350", "黑龙江省"},
	"三亚":  {"18.2528", "109.5119", "海南省"},
	"香港":  {"22.3193", "114.1694", "香港"},
	"澳门":  {"22.1987", "113.5439", "澳门"},
}

// Open-Meteo 天气响应结构
type omWeatherResp struct {
	Current struct {
		Temperature float64 `json:"temperature_2m"`
		Humidity    float64 `json:"relative_humidity_2m"`
		WeatherCode int     `json:"weather_code"`
		WindSpeed   float64 `json:"wind_speed_10m"`
	} `json:"current"`
	Daily struct {
		Time        []string  `json:"time"`
		WeatherCode []int     `json:"weather_code"`
		TMax        []float64 `json:"temperature_2m_max"`
		TMin        []float64 `json:"temperature_2m_min"`
		WindDir     []int     `json:"wind_direction_10m_dominant"`
		WindSpeed   []float64 `json:"wind_speed_10m_max"`
	} `json:"daily"`
}

// geocodeCity 用 Open-Meteo 地理编码兜底查询未知城市
func geocodeCity(city string) (lat, lon, province string, ok bool) {
	url := fmt.Sprintf("https://geocoding-api.open-meteo.com/v1/search?name=%s&count=1&language=zh&format=json", city)
	resp, err := SharedHTTPClient.Get(url)
	if err != nil {
		return "", "", "", false
	}
	defer resp.Body.Close()

	var data struct {
		Results []struct {
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
			Name      string  `json:"name"`
			Admin1    string  `json:"admin1"`
			Country   string  `json:"country"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return "", "", "", false
	}
	if len(data.Results) == 0 {
		return "", "", "", false
	}
	r := data.Results[0]
	prov := r.Admin1
	if prov == "" {
		prov = r.Country
	}
	return fmt.Sprintf("%f", r.Latitude), fmt.Sprintf("%f", r.Longitude), prov, true
}

// getWeatherFromOpenMeteo 通过 Open-Meteo 获取城市4天天气
func getWeatherFromOpenMeteo(city string) gin.H {
	result := gin.H{
		"ip":       "",
		"city":     city,
		"province": "",
		"weather":  []map[string]interface{}{},
		"tip":      "",
	}

	var lat, lon, province string
	var ok bool
	if coord, exist := cityCoords[city]; exist {
		lat, lon, province = coord[0], coord[1], coord[2]
		ok = true
	} else {
		lat, lon, province, ok = geocodeCity(city)
	}
	if !ok {
		log.Printf("[Weather] 未找到城市坐标: %s", city)
		result["tip"] = "暂不支持该城市"
		return result
	}
	result["province"] = province

	url := fmt.Sprintf(
		"https://api.open-meteo.com/v1/forecast?latitude=%s&longitude=%s"+
			"&daily=weather_code,temperature_2m_max,temperature_2m_min,wind_direction_10m_dominant,wind_speed_10m_max"+
			"&current=temperature_2m,relative_humidity_2m,weather_code,wind_speed_10m"+
			"&timezone=Asia%%2FShanghai&forecast_days=4", lat, lon)

	resp, err := SharedHTTPClient.Get(url)
	if err != nil {
		log.Printf("[Weather] Open-Meteo 请求失败: %v", err)
		return result
	}
	defer resp.Body.Close()

	var om omWeatherResp
	if err := json.NewDecoder(resp.Body).Decode(&om); err != nil {
		log.Printf("[Weather] Open-Meteo 解析失败: %v", err)
		return result
	}
	if len(om.Daily.Time) == 0 || len(om.Daily.WeatherCode) == 0 {
		return result
	}

	weatherList := make([]map[string]interface{}, 0, 4)
	for i := 0; i < len(om.Daily.Time) && i < 4; i++ {
		day := map[string]interface{}{
			"date":      om.Daily.Time[i],
			"week":      weekdayCN(om.Daily.Time[i]),
			"type":      wmoToText(om.Daily.WeatherCode[i]),
			"high":      fmt.Sprintf("%.0f°C", om.Daily.TMax[i]),
			"low":       fmt.Sprintf("%.0f°C", om.Daily.TMin[i]),
			"fengli":    kmhToLevel(om.Daily.WindSpeed[i]),
			"fengxiang": degToWindDir(om.Daily.WindDir[i]),
		}
		weatherList = append(weatherList, day)
	}
	result["weather"] = weatherList

	// 实时 tip
	curType := wmoToText(om.Current.WeatherCode)
	windLevel := kmhToLevel(om.Current.WindSpeed)
	result["tip"] = fmt.Sprintf("当前%s，温度%.0f°C，湿度%.0f%%，风力%s",
		curType, om.Current.Temperature, om.Current.Humidity, windLevel)

	return result
}

// ==================== 天气辅助函数 ====================

// weekdayCN 由日期字符串返回 "周X"
func weekdayCN(dateStr string) string {
	weekdays := []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}
	t, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return ""
	}
	return weekdays[int(t.Weekday())]
}

// wmoToText WMO 天气代码转中文天气描述（与前端 iconWeatherMap 匹配）
func wmoToText(code int) string {
	switch code {
	case 0, 1:
		return "晴"
	case 2:
		return "多云"
	case 3:
		return "阴"
	case 45, 48:
		return "雾"
	case 51, 53, 55:
		return "毛毛雨"
	case 56, 57:
		return "冻雨"
	case 61:
		return "小雨"
	case 63:
		return "中雨"
	case 65:
		return "大雨"
	case 66, 67:
		return "冻雨"
	case 71, 77:
		return "小雪"
	case 73:
		return "中雪"
	case 75:
		return "大雪"
	case 80:
		return "阵雨"
	case 81:
		return "强阵雨"
	case 82:
		return "暴雨"
	case 85:
		return "阵雪"
	case 86:
		return "大雪"
	case 95:
		return "雷阵雨"
	case 96, 99:
		return "雷阵雨并伴有冰雹"
	default:
		return "多云"
	}
}

// degToWindDir 风向角度转八方位中文
func degToWindDir(deg int) string {
	dirs := []string{"北风", "东北风", "东风", "东南风", "南风", "西南风", "西风", "西北风"}
	if deg < 0 {
		deg = 0
	}
	idx := ((deg % 360) + 360) % 360
	return dirs[int((idx+22)/45)%8]
}

// kmhToLevel 风速(km/h)转蒲福风级描述
func kmhToLevel(kmh float64) string {
	thresholds := []float64{1, 6, 12, 20, 29, 39, 50, 62, 75, 89, 103, 118}
	level := 0
	for i, t := range thresholds {
		if kmh < t {
			break
		}
		level = i + 1
	}
	if level > 12 {
		level = 12
	}
	return fmt.Sprintf("%d级", level)
}

// ListIP 获取IP统计
// @Summary 获取IP访问统计
// @Description 获取今日、昨日及总体的访问统计数据
func ListIP(c *gin.Context) {
	now := time.Now()

	// 今日时间范围
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	todayEnd := now

	// 昨日时间范围
	yesterday := now.AddDate(0, 0, -1)
	yesterdayStart := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 0, 0, 0, 0, now.Location())
	yesterdayEnd := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 23, 59, 59, 0, now.Location())

	// 统计总访问量
	var totalSum int64
	config.DB.Model(&models.IP{}).Count(&totalSum)

	// 统计今日访问量
	var todaySum int64
	config.DB.Model(&models.IP{}).Where("create_time BETWEEN ? AND ?", todayStart, todayEnd).Count(&todaySum)

	// 统计昨日访问量
	var yesterdaySum int64
	config.DB.Model(&models.IP{}).Where("create_time BETWEEN ? AND ?", yesterdayStart, yesterdayEnd).Count(&yesterdaySum)

	// 省份访问TOP10（所有时间）
	provinceAllTop := getProvinceStats(nil, nil, 10)

	// IP访问TOP10（所有时间）
	ipAllTop := getIPStats(nil, nil, 10)

	// 今日统计
	provinceTodayList := getProvinceStats(&todayStart, &todayEnd, 0)
	ipTodayList := getIPStats(&todayStart, &todayEnd, 0)
	userTodayList := getUserStats(todayStart, todayEnd)

	// 昨日统计
	provinceYesterdayList := getProvinceStats(&yesterdayStart, &yesterdayEnd, 0)
	ipYesterdayList := getIPStats(&yesterdayStart, &yesterdayEnd, 0)
	userYesterdayList := getUserStats(yesterdayStart, yesterdayEnd)

	data := map[string]interface{}{
		"total_sum":     totalSum,
		"today_sum":     todaySum,
		"yesterday_sum": yesterdaySum,
		"data": map[string]interface{}{
			"province_all_top": provinceAllTop,
			"ip_all_top":       ipAllTop,
			"today": map[string]interface{}{
				"province": provinceTodayList,
				"ip":       ipTodayList,
				"users":    userTodayList,
			},
			"yesterday": map[string]interface{}{
				"province": provinceYesterdayList,
				"ip":       ipYesterdayList,
				"users":    userYesterdayList,
			},
		},
	}

	response.Success(c, data)
}

// RecordIP 记录IP访问
// @Summary 记录IP访问
// @Description 记录用户访问的IP和地区信息
func RecordIP(c *gin.Context) {
	var req RecordIPRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Failure(c, "参数错误: "+err.Error())
		return
	}

	ip := GetClientIP(c)

	// 从 Token 获取 userId（已登录则取 token 中的 userId，未登录则为 0）
	userID := 0
	if client, exists := c.Get("client"); exists {
		if clientInfo, ok := client.(*models.Client); ok {
			userID = int(clientInfo.UserID)
		}
	}

	currentTime := time.Now()
	todayStart := time.Date(currentTime.Year(), currentTime.Month(), currentTime.Day(), 0, 0, 0, 0, currentTime.Location())
	todayEnd := time.Date(currentTime.Year(), currentTime.Month(), currentTime.Day(), 23, 59, 59, 0, currentTime.Location())

	if userID > 0 {
		handleUserIPRecord(userID, ip, req.Province, req.City, todayStart, todayEnd, currentTime)
	} else {
		handleAnonymousIPRecord(ip, req.Province, req.City, todayStart, todayEnd, currentTime)
	}

	response.SuccessMessage(c, "记录成功")
}

// MapData 获取地图数据
// @Summary 获取地图数据
// @Description 返回地图JSON数据
func MapData(c *gin.Context) {
	file, err := os.ReadFile(GetStaticFilePath("map.json"))
	if err != nil {
		response.Failure(c, "读取地图数据失败")
		return
	}

	var data interface{}
	if err := json.Unmarshal(file, &data); err != nil {
		response.Failure(c, "解析地图数据失败")
		return
	}

	response.Success(c, data)
}

// UserMapData 获取用户地图数据
// @Summary 获取用户分布地图
// @Description 按省份统计用户分布
func UserMapData(c *gin.Context) {
	type Result struct {
		Province string
		Count    int64
	}

	var results []Result
	config.DB.Model(&models.Client{}).
		Select("province, COUNT(*) as count").
		Where("province IS NOT NULL AND province != ''").
		Group("province").
		Scan(&results)

	// 构建省份映射
	provinceMap := make(map[string]int64)
	for _, r := range results {
		provinceMap[r.Province] = r.Count
	}

	// 读取JSON模板并合并数据
	data := loadAndMergeProvinceData(GetStaticFilePath("user.json"), provinceMap)
	response.Success(c, data)
}

// ==================== 辅助函数 ====================

// getProvinceStats 获取省份统计
func getProvinceStats(start, end *time.Time, limit int) []map[string]interface{} {
	type CountResult struct {
		Province string
		City     string
		Count    int64
	}

	query := config.DB.Model(&models.IP{}).
		Select("province, city, COUNT(*) as count").
		Where("province IS NOT NULL AND province != ''")

	if start != nil && end != nil {
		query = query.Where("create_time BETWEEN ? AND ?", *start, *end)
	}

	query = query.Group("province, city").Order("count DESC")
	if limit > 0 {
		query = query.Limit(limit)
	}

	var results []CountResult
	query.Scan(&results)

	data := make([]map[string]interface{}, 0, len(results))
	for _, r := range results {
		city := r.City
		if city == "" {
			city = "-"
		}
		data = append(data, map[string]interface{}{
			"province": r.Province,
			"city":     city,
			"count":    r.Count,
		})
	}
	return data
}

// getIPStats 获取IP统计
func getIPStats(start, end *time.Time, limit int) []map[string]interface{} {
	type CountResult struct {
		Name     string
		Province string
		City     string
		Count    int64
	}

	query := config.DB.Model(&models.IP{}).
		Select("ip as name, province, city, COUNT(*) as count").
		Where("ip IS NOT NULL AND ip != ''")

	if start != nil && end != nil {
		query = query.Where("create_time BETWEEN ? AND ?", *start, *end)
	}

	query = query.Group("ip, province, city").Order("count DESC")
	if limit > 0 {
		query = query.Limit(limit)
	}

	var results []CountResult
	query.Scan(&results)

	data := make([]map[string]interface{}, 0, len(results))
	for _, r := range results {
		data = append(data, map[string]interface{}{
			"ip":       r.Name,
			"province": r.Province,
			"city":     r.City,
			"count":    r.Count,
		})
	}
	return data
}

// getUserStats 获取访问用户统计
func getUserStats(start, end time.Time) []map[string]interface{} {
	var userIDs []int
	config.DB.Model(&models.IP{}).
		Where("create_time BETWEEN ? AND ? AND user_id > 0", start, end).
		Distinct("user_id").
		Pluck("user_id", &userIDs)

	if len(userIDs) == 0 {
		return []map[string]interface{}{}
	}

	// 批量查询用户信息
	uintIDs := make([]uint, len(userIDs))
	for i, id := range userIDs {
		uintIDs[i] = uint(id)
	}
	clientMap := batchGetUserClients(uintIDs)

	data := make([]map[string]interface{}, 0, len(userIDs))
	for _, uid := range userIDs {
		if client, ok := clientMap[uint(uid)]; ok {
			data = append(data, map[string]interface{}{
				"userId":   client.UserID,
				"avatar":   client.Avatar,
				"userName": client.Username,
			})
		}
	}
	return data
}

// handleUserIPRecord 处理有用户ID的IP记录
func handleUserIPRecord(userID int, ip, province, city string, todayStart, todayEnd, currentTime time.Time) {
	// 检查今天这个用户用这个IP是否已经访问过
	var userIPRecord models.IP
	err := config.DB.Where("ip = ? AND user_id = ? AND create_time BETWEEN ? AND ?",
		ip, userID, todayStart, todayEnd).First(&userIPRecord).Error

	if err == nil {
		// 已有记录，更新信息
		userIPRecord.Province = &province
		userIPRecord.City = &city
		userIPRecord.CreateTime = currentTime
		config.DB.Save(&userIPRecord)
		return
	}

	// 检查是否有今天这个IP的匿名记录
	var anonymousRecord models.IP
	err = config.DB.Where("ip = ? AND user_id = 0 AND create_time BETWEEN ? AND ?",
		ip, todayStart, todayEnd).First(&anonymousRecord).Error

	if err == nil {
		// 有匿名记录，更新为该用户的记录
		anonymousRecord.UserID = userID
		anonymousRecord.Province = &province
		anonymousRecord.City = &city
		anonymousRecord.CreateTime = currentTime
		config.DB.Save(&anonymousRecord)
		return
	}

	// 检查今天这个IP是否有任何记录
	var anyRecord models.IP
	err = config.DB.Where("ip = ? AND create_time BETWEEN ? AND ?",
		ip, todayStart, todayEnd).First(&anyRecord).Error

	if err != nil {
		// 完全没有记录，创建新记录
		createIPRecord(userID, ip, province, city, currentTime)
	} else if anyRecord.UserID == 0 {
		// 有匿名记录，更新它
		anyRecord.UserID = userID
		anyRecord.Province = &province
		anyRecord.City = &city
		anyRecord.CreateTime = currentTime
		config.DB.Save(&anyRecord)
	} else {
		// 已有其他用户的记录，为当前用户创建新记录
		createIPRecord(userID, ip, province, city, currentTime)
	}
}

// handleAnonymousIPRecord 处理匿名IP记录
func handleAnonymousIPRecord(ip, province, city string, todayStart, todayEnd, currentTime time.Time) {
	var anonymousRecord models.IP
	err := config.DB.Where("ip = ? AND user_id = 0 AND create_time BETWEEN ? AND ?",
		ip, todayStart, todayEnd).First(&anonymousRecord).Error

	if err == nil {
		// 已有匿名记录，更新信息
		anonymousRecord.Province = &province
		anonymousRecord.City = &city
		anonymousRecord.CreateTime = currentTime
		config.DB.Save(&anonymousRecord)
		return
	}

	// 检查是否有该IP的其他用户记录
	var anyUserRecord models.IP
	err = config.DB.Where("ip = ? AND user_id > 0 AND create_time BETWEEN ? AND ?",
		ip, todayStart, todayEnd).First(&anyUserRecord).Error

	if err != nil {
		// 今天这个IP完全没有记录，创建匿名记录
		createIPRecord(0, ip, province, city, currentTime)
	}
	// 如果已有登录用户用这个IP访问过，不再创建匿名记录
}

// createIPRecord 创建IP记录
func createIPRecord(userID int, ip, province, city string, createTime time.Time) {
	newIP := models.IP{
		UserID:     userID,
		IP:         &ip,
		Province:   &province,
		City:       &city,
		CreateTime: createTime,
		DCount:     1,
		MCount:     1,
	}
	config.DB.Create(&newIP)
}

// loadAndMergeProvinceData 加载并合并省份数据
func loadAndMergeProvinceData(jsonPath string, provinceMap map[string]int64) []map[string]interface{} {
	file, err := os.ReadFile(jsonPath)
	if err != nil {
		// 读取失败，直接返回数据库数据
		return convertProvinceMapToSlice(provinceMap)
	}

	var provinces []ProvinceData
	if err := json.Unmarshal(file, &provinces); err != nil {
		return convertProvinceMapToSlice(provinceMap)
	}

	// 合并数据
	data := make([]map[string]interface{}, 0, len(provinces))
	for _, p := range provinces {
		value := p.Value
		for dbProvince, count := range provinceMap {
			if strings.Contains(p.Name, dbProvince) || strings.Contains(dbProvince, p.Name) {
				value = strconv.FormatInt(count, 10)
				break
			}
		}
		data = append(data, map[string]interface{}{
			"name":  p.Name,
			"value": value,
		})
	}

	return data
}

// convertProvinceMapToSlice 将省份映射转为切片
func convertProvinceMapToSlice(provinceMap map[string]int64) []map[string]interface{} {
	data := make([]map[string]interface{}, 0, len(provinceMap))
	for province, count := range provinceMap {
		data = append(data, map[string]interface{}{
			"name":  province,
			"value": count,
		})
	}
	return data
}
