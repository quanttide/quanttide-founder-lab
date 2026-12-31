package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

/* ================= 数据模型（对齐定稿 HTML 字段） ================= */

type Family struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Members        []string          `json:"members"`
	Locations      []string          `json:"locations"` // 快递取回后可放的区域
	Rooms          []string          `json:"rooms"`     // 收纳区域
	AreaRules      map[string]string `json:"areaRules"`
	RemindDeadline bool              `json:"remindDeadline"`
	RemindLocation bool              `json:"remindLocation"`
}

type Event struct {
	Time   string `json:"t"`
	Actor  string `json:"actor,omitempty"`
	Text   string `json:"text"`
	Source string `json:"source,omitempty"`
}

type Item struct {
	ID          int             `json:"id"`
	FamilyID    string          `json:"familyId"`
	Type        string          `json:"type"`
	Title       string          `json:"title"`
	Source      string          `json:"source,omitempty"`
	Recipient   string          `json:"recipient"`
	Code        string          `json:"code"`
	Tail        string          `json:"tail"`
	Station     string          `json:"station"`
	Courier     string          `json:"courier"`
	TrackingNo  string          `json:"trackingNo"`
	DeliveredAt string          `json:"deliveredAt"`
	Deadline    string          `json:"deadline"`
	Area        string          `json:"area"`
	Status      string          `json:"status"` // waiting / claimed / picked / stored / archived
	Note        string          `json:"note"`
	ClaimedBy   string          `json:"claimedBy"`
	PickedBy    string          `json:"pickedBy"`
	Location    string          `json:"location"`
	Events      []Event         `json:"events"`
	Version     int             `json:"version"`
	CreatedAt   string          `json:"createdAt"`
	UpdatedAt   string          `json:"updatedAt"`
	ArchivedAt  string          `json:"archivedAt,omitempty"`
	Reminded    map[string]bool `json:"reminded,omitempty"`
}

type StorageItem struct {
	ID            int     `json:"id"`
	FamilyID      string  `json:"familyId"`
	Name          string  `json:"name"`
	Room          string  `json:"room"`
	Spot          string  `json:"spot"`
	Note          string  `json:"note"`
	RecordedBy    string  `json:"recordedBy"`
	UpdatedAt     string  `json:"updatedAt"`
	FromParcelID  int     `json:"fromParcelId,omitempty"`
	IsFromExpress bool    `json:"isFromExpress,omitempty"`
	Events        []Event `json:"events"`
}

type DraftItem struct {
	Title       string `json:"title"`
	Recipient   string `json:"recipient"`
	Code        string `json:"code"`
	Tail        string `json:"tail"`
	Station     string `json:"station"`
	Courier     string `json:"courier"`
	TrackingNo  string `json:"trackingNo"`
	DeliveredAt string `json:"deliveredAt"`
	Area        string `json:"area"`
	Note        string `json:"note"`
	Source      string `json:"source"`
}

type StorageDraft struct {
	Name   string `json:"name"`
	Room   string `json:"room"`
	Spot   string `json:"spot"`
	Note   string `json:"note"`
	Source string `json:"source,omitempty"`
}

type Reminder struct {
	ID        string `json:"id"`
	FamilyID  string `json:"familyId"`
	ItemID    int    `json:"itemId"`
	Type      string `json:"type"` // deadline / location
	Text      string `json:"text"`
	CreatedAt string `json:"createdAt"`
	Sent      bool   `json:"sent"`
}

type DB struct {
	Families       map[string]*Family `json:"families"`
	Items          []*Item            `json:"items"`
	StorageItems   []*StorageItem     `json:"storageItems"`
	Reminders      []*Reminder        `json:"reminders"`
	NextID         int                `json:"nextId"`
	NextStorageID  int                `json:"nextStorageId"`
}

/* ================= 存储层 ================= */

type Store struct {
	mu   sync.RWMutex
	path string
	db   DB
}

func NewStore(path string) *Store {
	s := &Store{path: path}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &s.db); err == nil {
			if s.db.Families == nil {
				s.db.Families = map[string]*Family{}
			}
			if s.db.NextID == 0 {
				s.db.NextID = 100
			}
			if s.db.NextStorageID == 0 {
				s.db.NextStorageID = 200
			}
			return s
		}
	}
	s.seed()
	s.saveLocked()
	return s
}

func (s *Store) saveLocked() {
	b, err := json.MarshalIndent(s.db, "", "  ")
	if err != nil {
		log.Println("marshal db error:", err)
		return
	}
	_ = os.WriteFile(s.path, b, 0644)
}

func (s *Store) seed() {
	s.db = DB{
		Families: map[string]*Family{
			"fam_1": {
				ID:             "fam_1",
				Name:           "咱们仨",
				Members:        []string{"我", "爸", "妈（王光霞）"},
				Locations:      []string{"鞋柜", "玄关", "客厅", "厨房", "冰箱", "阳台"},
				Rooms:          []string{"玄关", "客厅", "厨房", "书房", "鞋柜", "冰箱", "阳台"},
				AreaRules:      map[string]string{"港汇": "港汇中心", "兔喜": "港汇中心", "极兔专营": "港汇中心", "菜鸟驿站-101": "港汇中心"},
				RemindDeadline: true,
				RemindLocation: true,
			},
		},
		NextID:        30,
		NextStorageID: 110,
		Items: []*Item{
			{
				ID:          21,
				FamilyID:    "fam_1",
				Type:        "parcel",
				Title:       "古法红糖",
				Source:      "拼多多订单截图 + 妈妈微信",
				Recipient:   "家",
				Code:        "H-3-19004",
				Station:     "兔喜快递超市代收点（港汇中心商业街菜鸟驿站-101）",
				Courier:     "中通快递",
				TrackingNo:  "79170109462716",
				DeliveredAt: "今天 14:18 送达",
				Deadline:    "驿站营业时尽快取",
				Area:        "港汇中心",
				Status:      "waiting",
				Note:        "上午没拿到，门没开；和极兔那个都没拿",
				Version:     1,
				CreatedAt:   "2026-12-20 09:10",
				UpdatedAt:   "2026-12-20 16:20",
				Events: []Event{
					{Time: "昨天 上午", Actor: "妈", Text: "红糖到了。去拿一下哦", Source: "chat_paste"},
					{Time: "昨天 16:18", Actor: "妈", Text: "两个都没拿哦。红糖上午没拿到，门没开", Source: "chat_paste"},
				},
				Reminded: map[string]bool{},
			},
			{
				ID:          22,
				FamilyID:    "fam_1",
				Type:        "parcel",
				Title:       "极兔速递包裹",
				Source:      "妈妈微信转发短信",
				Recipient:   "家",
				Code:        "16-5-0578",
				Tail:        "4974",
				Station:     "港汇极兔专营形象店",
				Courier:     "极兔速递",
				DeliveredAt: "昨天 到店",
				Deadline:    "尽快取",
				Area:        "港汇中心",
				Status:      "waiting",
				Note:        "两个都没拿哦，和红糖一起还没取",
				Version:     1,
				CreatedAt:   "2026-12-20 16:16",
				UpdatedAt:   "2026-12-20 16:18",
				Events: []Event{
					{Time: "昨天 16:16", Actor: "妈", Text: "转发：【极兔速递】凭16-5-0578到港汇极兔专营形象店取尾号4974包裹", Source: "sms"},
				},
				Reminded: map[string]bool{},
			},
		},
		StorageItems: []*StorageItem{
			{
				ID: 101, FamilyID: "fam_1", Name: "护照（2本）", Room: "书房", Spot: "书柜第二层 · 蓝色文件袋",
				Note: "全家护照都在这个袋子里，办证/出国拿", RecordedBy: "妈", UpdatedAt: "3天前",
				Events: []Event{{Time: "3天前", Actor: "妈", Text: "妈妈 记下了位置：书房 书柜第二层 蓝色文件袋"}},
			},
			{
				ID: 102, FamilyID: "fam_1", Name: "户口本 / 房产证", Room: "书房", Spot: "书柜第二层 · 蓝色文件袋",
				Note: "和护照放一起，别和旧文件混", RecordedBy: "妈", UpdatedAt: "3天前",
				Events: []Event{{Time: "3天前", Actor: "妈", Text: "妈妈 记下了位置：书房 书柜第二层 蓝色文件袋"}},
			},
			{
				ID: 103, FamilyID: "fam_1", Name: "备用钥匙", Room: "玄关", Spot: "鞋柜顶抽屉",
				Note: "家门钥匙 + 电瓶车备用钥匙", RecordedBy: "爸", UpdatedAt: "昨天",
				Events: []Event{{Time: "昨天", Actor: "爸", Text: "爸爸 记下了位置：玄关 鞋柜顶抽屉"}},
			},
			{
				ID: 104, FamilyID: "fam_1", Name: "常用药（降压药/创可贴）", Room: "客厅", Spot: "电视柜左抽屉",
				Note: "降压药在左边，创可贴放小盒里", RecordedBy: "妈", UpdatedAt: "2天前",
				Events: []Event{{Time: "2天前", Actor: "妈", Text: "妈妈 记下了位置：客厅 电视柜左抽屉"}},
			},
			{
				ID: 105, FamilyID: "fam_1", Name: "充电器与数据线", Room: "客厅", Spot: "电视柜右抽屉",
				Note: "Type-C 两根，苹果线一根", RecordedBy: "我", UpdatedAt: "昨天",
				Events: []Event{{Time: "昨天", Actor: "我", Text: "我 记下了位置：客厅 电视柜右抽屉"}},
			},
			{
				ID: 106, FamilyID: "fam_1", Name: "针线盒 / 剪刀", Room: "阳台", Spot: "储物柜第一层",
				Note: "红色收纳盒里", RecordedBy: "妈", UpdatedAt: "1周前",
				Events: []Event{{Time: "1周前", Actor: "妈", Text: "妈妈 记下了位置：阳台 储物柜第一层"}},
			},
		},
	}
}

func cloneItem(it *Item) *Item {
	if it == nil {
		return nil
	}
	cp := *it
	cp.Events = append([]Event(nil), it.Events...)
	if it.Reminded != nil {
		cp.Reminded = make(map[string]bool, len(it.Reminded))
		for k, v := range it.Reminded {
			cp.Reminded[k] = v
		}
	}
	return &cp
}

func cloneStorage(it *StorageItem) *StorageItem {
	if it == nil {
		return nil
	}
	cp := *it
	cp.Events = append([]Event(nil), it.Events...)
	return &cp
}

func (s *Store) GetFamily(id string) *Family {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fam := s.db.Families[id]
	if fam == nil {
		return nil
	}
	cp := *fam
	return &cp
}

func (s *Store) ListItems(familyID string, archived bool) []*Item {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*Item
	for _, it := range s.db.Items {
		if it.FamilyID != familyID {
			continue
		}
		if archived && it.Status != "archived" {
			continue
		}
		if !archived && it.Status == "archived" {
			continue
		}
		out = append(out, cloneItem(it))
	}
	return out
}

func (s *Store) GetItem(familyID string, id int) *Item {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, it := range s.db.Items {
		if it.FamilyID == familyID && it.ID == id {
			return cloneItem(it)
		}
	}
	return nil
}

func (s *Store) ListStorage(familyID, room, q string) []*StorageItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ql := strings.ToLower(strings.TrimSpace(q))
	var out []*StorageItem
	for _, it := range s.db.StorageItems {
		if it.FamilyID != familyID {
			continue
		}
		if room != "" && room != "全部" && it.Room != room {
			continue
		}
		if ql != "" {
			hay := strings.ToLower(it.Name + " " + it.Room + " " + it.Spot + " " + it.Note)
			if !strings.Contains(hay, ql) {
				continue
			}
		}
		out = append(out, cloneStorage(it))
	}
	return out
}

func (s *Store) GetStorage(familyID string, id int) *StorageItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, it := range s.db.StorageItems {
		if it.FamilyID == familyID && it.ID == id {
			return cloneStorage(it)
		}
	}
	return nil
}

func nowStr() string { return time.Now().Format("2006-01-02 15:04") }

/* ================= 解析器 ================= */

func inferArea(family *Family, station string) string {
	for k, v := range family.AreaRules {
		if strings.Contains(station, k) {
			return v
		}
	}
	return ""
}

func ParseRawInput(family *Family, raw, source string) []DraftItem {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var drafts []DraftItem

	// 1. 快递短信模式
	reSMS := regexp.MustCompile(`【([^】]+)】(?:凭)?\s*([A-Za-z0-9-]+)\s*到\s*([^\s取]+)\s*取(?:尾号\s*(\d+))?`)
	if m := reSMS.FindStringSubmatch(raw); len(m) > 0 {
		courier, code, station, tail := m[1], m[2], m[3], ""
		if len(m) > 4 {
			tail = m[4]
		}
		drafts = append(drafts, DraftItem{
			Title: courier + "包裹", Recipient: "家", Code: code, Tail: tail,
			Station: station, Courier: courier, Area: inferArea(family, station), Source: "sms",
		})
	}

	// 2. 拼多多 / 取件码订单模式
	reCode := regexp.MustCompile(`取件码\s*([A-Za-z0-9-]+)`)
	reTrack := regexp.MustCompile(`(中通快递|圆通|申通|韵达|顺丰|极兔)[:：\s]*(\d{6,})`)
	reTime := regexp.MustCompile(`(今天|昨天)?\s*\d{1,2}:\d{2}\s*送达`)
	if reCode.MatchString(raw) || strings.Contains(raw, "兔喜") || strings.Contains(raw, "菜鸟驿站-101") {
		d := DraftItem{Title: "古法红糖", Recipient: "家", Source: "pdd_screenshot"}
		if m := reCode.FindStringSubmatch(raw); len(m) > 0 {
			d.Code = m[1]
		}
		if m := reTrack.FindStringSubmatch(raw); len(m) > 0 {
			d.Courier, d.TrackingNo = m[1], m[2]
		}
		if m := reTime.FindString(raw); m != "" {
			d.DeliveredAt = m
		}
		if strings.Contains(raw, "兔喜") {
			d.Station = "兔喜快递超市代收点（港汇中心商业街菜鸟驿站-101）"
		} else {
			d.Station = "港汇中心商业街菜鸟驿站-101"
		}
		d.Area = inferArea(family, d.Station)
		if strings.Contains(raw, "门没开") {
			d.Note = "上午没拿到，门没开"
		}
		drafts = append(drafts, d)
	}

	// 3. 口语句子
	if len(drafts) == 0 {
		reArrive := regexp.MustCompile(`(.+?)到了`)
		title := "待取物品"
		if m := reArrive.FindStringSubmatch(raw); len(m) > 1 {
			title = strings.Trim(m[1], " ，。,.!！")
		}
		d := DraftItem{Title: title, Recipient: "家", Station: title + "（待补位置）", Source: source}
		if strings.Contains(raw, "门没开") || strings.Contains(raw, "没拿到") || strings.Contains(raw, "没取") || strings.Contains(raw, "都没拿") {
			d.Note = raw
		}
		drafts = append(drafts, d)
	}
	return drafts
}

func ParseStorageRaw(text, source string) StorageDraft {
	text = strings.TrimSpace(text)
	d := StorageDraft{Room: "客厅", Source: source}
	if text == "" {
		return d
	}
	m := regexp.MustCompile(`^(.+?)(?:放在|收在|在)(.+)$`).FindStringSubmatch(text)
	if len(m) > 0 {
		d.Name = strings.Trim(m[1], " ，。,.!！")
		rest := strings.TrimSpace(m[2])
		roomMatch := regexp.MustCompile(`(玄关|客厅|厨房|书房|鞋柜|冰箱|阳台|卧室)`).FindStringSubmatch(rest)
		if len(roomMatch) > 0 {
			d.Room = roomMatch[1]
			d.Spot = strings.TrimSpace(strings.Replace(rest, roomMatch[1], "", 1))
		} else {
			d.Spot = rest
		}
	} else {
		d.Name = text
	}
	if d.Spot == "" {
		d.Spot = "主位置"
	}
	return d
}

/* ================= 快递写入/合并 ================= */

func (s *Store) UpsertDrafts(familyID, actor string, drafts []DraftItem) ([]*Item, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fam := s.db.Families[familyID]
	if fam == nil {
		return nil, []string{"family not found"}
	}

	var results []*Item
	var msgs []string

	for _, d := range drafts {
		var target *Item
		for _, it := range s.db.Items {
			if it.FamilyID != familyID || it.Status == "archived" {
				continue
			}
			if d.Code != "" && it.Code == d.Code {
				target = it
				break
			}
			if d.TrackingNo != "" && it.TrackingNo == d.TrackingNo {
				target = it
				break
			}
			if d.Title != "" && it.Title == d.Title {
				target = it
				break
			}
		}

		if target != nil {
			if d.Title != "" && (target.Title == "" || target.Title == "待取物品") {
				target.Title = d.Title
			}
			if d.Code != "" && target.Code == "" {
				target.Code = d.Code
			}
			if d.Tail != "" && target.Tail == "" {
				target.Tail = d.Tail
			}
			if d.Station != "" && (target.Station == "" || strings.Contains(target.Station, "待补")) {
				target.Station = d.Station
			}
			if d.Courier != "" && target.Courier == "" {
				target.Courier = d.Courier
			}
			if d.TrackingNo != "" && target.TrackingNo == "" {
				target.TrackingNo = d.TrackingNo
			}
			if d.DeliveredAt != "" && target.DeliveredAt == "" {
				target.DeliveredAt = d.DeliveredAt
			}
			if d.Area != "" && target.Area == "" {
				target.Area = d.Area
			}
			if d.Note != "" {
				target.Note = d.Note
			}
			target.Version++
			target.UpdatedAt = nowStr()
			text := fmt.Sprintf("补全信息：%s · %s", target.Code, target.Station)
			if target.TrackingNo != "" {
				text += " · " + target.TrackingNo
			}
			if d.Note != "" {
				text += "；备注：" + d.Note
			}
			target.Events = append(target.Events, Event{Time: "刚刚", Actor: actor, Text: text, Source: d.Source})
			results = append(results, cloneItem(target))
			msgs = append(msgs, "已合并补全到："+target.Title)
			continue
		}

		s.db.NextID++
		if d.Recipient == "" {
			d.Recipient = "家"
		}
		if d.Station == "" {
			d.Station = "待补充位置"
		}
		if d.Area == "" {
			d.Area = inferArea(fam, d.Station)
		}
		it := &Item{
			ID: s.db.NextID, FamilyID: familyID, Type: "parcel",
			Title: d.Title, Source: d.Source, Recipient: d.Recipient,
			Code: d.Code, Tail: d.Tail, Station: d.Station, Courier: d.Courier,
			TrackingNo: d.TrackingNo, DeliveredAt: d.DeliveredAt, Deadline: "尽快取",
			Area: d.Area, Status: "waiting", Note: d.Note, Version: 1,
			CreatedAt: nowStr(), UpdatedAt: nowStr(), Reminded: map[string]bool{},
			Events: []Event{{Time: "刚刚", Actor: actor, Text: "记下来了：" + d.Title, Source: d.Source}},
		}
		if d.Note != "" {
			it.Events = append(it.Events, Event{Time: "刚刚", Actor: actor, Text: "备注：" + d.Note, Source: d.Source})
		}
		s.db.Items = append([]*Item{it}, s.db.Items...)
		results = append(results, cloneItem(it))
		msgs = append(msgs, "已新增："+it.Title)
	}

	s.saveLocked()
	return results, msgs
}

/* ================= 快递状态动作 ================= */

type ActionReq struct {
	Action   string `json:"action"` // claim / pickup / store / archive / note / undo
	Actor    string `json:"actor"`
	Location string `json:"location,omitempty"`
	Note     string `json:"note,omitempty"`
	Version  int    `json:"version,omitempty"`
}

func (s *Store) syncParcelToStorageLocked(p *Item, loc, actor string) {
	for _, st := range s.db.StorageItems {
		if st.FamilyID == p.FamilyID && st.FromParcelID == p.ID {
			old := st.Room + " " + st.Spot
			st.Room = loc
			st.Spot = "快递拆包暂放"
			st.RecordedBy = actor
			st.UpdatedAt = "刚刚"
			st.Events = append(st.Events, Event{
				Time: "刚刚", Actor: actor,
				Text: fmt.Sprintf("快递取回，位置更新为 %s（原 %s）", loc, old),
			})
			return
		}
	}
	s.db.NextStorageID++
	st := &StorageItem{
		ID: s.db.NextStorageID, FamilyID: p.FamilyID,
		Name: p.Title, Room: loc, Spot: "快递拆包暂放",
		Note: p.Note, RecordedBy: actor, UpdatedAt: "刚刚",
		FromParcelID: p.ID, IsFromExpress: true,
		Events: []Event{{Time: "刚刚", Actor: actor, Text: fmt.Sprintf("快递取回，从驿站放到 %s，自动同步到收纳", loc)}},
	}
	s.db.StorageItems = append([]*StorageItem{st}, s.db.StorageItems...)
}

func (s *Store) DoAction(familyID string, id int, req ActionReq) (*Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var it *Item
	for _, x := range s.db.Items {
		if x.FamilyID == familyID && x.ID == id {
			it = x
			break
		}
	}
	if it == nil {
		return nil, fmt.Errorf("item not found")
	}
	if req.Version != 0 && it.Version != req.Version {
		return nil, fmt.Errorf("version conflict, current=%d", it.Version)
	}
	if it.Status == "archived" && req.Action != "note" {
		return nil, fmt.Errorf("item already archived")
	}

	switch req.Action {
	case "claim":
		if it.Status != "waiting" {
			return nil, fmt.Errorf("only waiting can claim, current=%s", it.Status)
		}
		it.Status = "claimed"
		it.ClaimedBy = req.Actor
		it.Events = append(it.Events, Event{Time: "刚刚", Actor: req.Actor, Text: req.Actor + " 认领了，顺路去取", Source: "manual"})
	case "pickup":
		if it.Status == "picked" || it.Status == "stored" || it.Status == "archived" {
			return nil, fmt.Errorf("cannot pickup in status %s", it.Status)
		}
		if it.Status == "waiting" {
			it.ClaimedBy = req.Actor
			it.Events = append(it.Events, Event{Time: "刚刚", Actor: req.Actor, Text: req.Actor + " 直接去取了", Source: "manual"})
		}
		it.Status = "picked"
		it.PickedBy = req.Actor
		it.Events = append(it.Events, Event{Time: "刚刚", Actor: req.Actor, Text: req.Actor + " 已取件，还没放好", Source: "manual"})
	case "store":
		if it.Status != "picked" {
			return nil, fmt.Errorf("only picked can store, current=%s", it.Status)
		}
		if req.Location == "" {
			return nil, fmt.Errorf("location required")
		}
		it.Status = "stored"
		it.Location = req.Location
		it.Events = append(it.Events, Event{Time: "刚刚", Actor: req.Actor, Text: fmt.Sprintf("%s 放到了 %s（已同步收纳）", req.Actor, req.Location), Source: "manual"})
		s.syncParcelToStorageLocked(it, req.Location, req.Actor)
	case "archive":
		if it.Status != "stored" {
			return nil, fmt.Errorf("only stored can archive, current=%s", it.Status)
		}
		it.Status = "archived"
		it.ArchivedAt = nowStr()
		it.Events = append(it.Events, Event{Time: "刚刚", Actor: req.Actor, Text: "已归档，这件事翻篇了", Source: "manual"})
	case "note":
		if strings.TrimSpace(req.Note) == "" {
			return nil, fmt.Errorf("note required")
		}
		it.Note = req.Note
		it.Events = append(it.Events, Event{Time: "刚刚", Actor: req.Actor, Text: "补充情况：" + req.Note, Source: "manual"})
	case "undo":
		if it.Status != "claimed" {
			return nil, fmt.Errorf("only claimed can undo, current=%s", it.Status)
		}
		it.Status = "waiting"
		it.ClaimedBy = ""
		it.Events = append(it.Events, Event{Time: "刚刚", Actor: req.Actor, Text: req.Actor + " 撤销了认领", Source: "manual"})
	default:
		return nil, fmt.Errorf("unknown action")
	}

	it.Version++
	it.UpdatedAt = nowStr()
	s.saveLocked()
	return cloneItem(it), nil
}

/* ================= 收纳动作 ================= */

type StorageActionReq struct {
	Action string `json:"action"` // move / note
	Actor  string `json:"actor"`
	Room   string `json:"room,omitempty"`
	Spot   string `json:"spot,omitempty"`
	Note   string `json:"note,omitempty"`
}

func (s *Store) CreateStorage(familyID, actor string, d StorageDraft) (*StorageItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(d.Name) == "" {
		return nil, fmt.Errorf("name required")
	}
	if strings.TrimSpace(d.Spot) == "" {
		return nil, fmt.Errorf("spot required")
	}
	if d.Room == "" {
		d.Room = "客厅"
	}
	s.db.NextStorageID++
	st := &StorageItem{
		ID: s.db.NextStorageID, FamilyID: familyID,
		Name: d.Name, Room: d.Room, Spot: d.Spot, Note: d.Note,
		RecordedBy: actor, UpdatedAt: "刚刚",
		Events: []Event{{Time: "刚刚", Actor: actor, Text: fmt.Sprintf("%s 记下了位置：%s %s", actor, d.Room, d.Spot)}},
	}
	s.db.StorageItems = append([]*StorageItem{st}, s.db.StorageItems...)
	s.saveLocked()
	return cloneStorage(st), nil
}

func (s *Store) DoStorageAction(familyID string, id int, req StorageActionReq) (*StorageItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var it *StorageItem
	for _, x := range s.db.StorageItems {
		if x.FamilyID == familyID && x.ID == id {
			it = x
			break
		}
	}
	if it == nil {
		return nil, fmt.Errorf("storage item not found")
	}

	switch req.Action {
	case "move":
		newRoom := strings.TrimSpace(req.Room)
		newSpot := strings.TrimSpace(req.Spot)
		if newRoom == "" {
			newRoom = it.Room
		}
		if newSpot == "" {
			newSpot = "主位置"
		}
		if newRoom == it.Room && newSpot == it.Spot {
			return nil, fmt.Errorf("位置没变")
		}
		oldDesc := it.Room + " " + it.Spot
		it.Room = newRoom
		it.Spot = newSpot
		it.RecordedBy = req.Actor
		it.UpdatedAt = "刚刚"
		it.Events = append(it.Events, Event{
			Time: "刚刚", Actor: req.Actor,
			Text: fmt.Sprintf("%s 把它从 %s 挪到了 %s %s", req.Actor, oldDesc, newRoom, newSpot),
		})
	case "note":
		if strings.TrimSpace(req.Note) == "" {
			return nil, fmt.Errorf("note required")
		}
		it.Note = req.Note
		it.RecordedBy = req.Actor
		it.UpdatedAt = "刚刚"
		it.Events = append(it.Events, Event{Time: "刚刚", Actor: req.Actor, Text: "补充备注：" + req.Note})
	default:
		return nil, fmt.Errorf("unknown storage action")
	}

	s.saveLocked()
	return cloneStorage(it), nil
}

/* ================= 同区域聚合 ================= */

type AreaGroup struct {
	Area   string   `json:"area"`
	Count  int      `json:"count"`
	Titles []string `json:"titles"`
	Tip    string   `json:"tip"`
}

func BuildAreaGroups(items []*Item) []AreaGroup {
	m := map[string][]string{}
	for _, it := range items {
		if it.Area == "" {
			continue
		}
		m[it.Area] = append(m[it.Area], it.Title)
	}
	var out []AreaGroup
	for area, titles := range m {
		g := AreaGroup{Area: area, Count: len(titles), Titles: titles}
		if len(titles) >= 2 {
			g.Tip = fmt.Sprintf("%s有 %d 件待取：%s，可顺路一起拿", area, len(titles), strings.Join(titles, " + "))
		}
		out = append(out, g)
	}
	return out
}

/* ================= 提醒扫描 ================= */

func (s *Store) ScanReminders() []Reminder {
	s.mu.Lock()
	defer s.mu.Unlock()

	var newRem []Reminder
	now := time.Now()

	for _, fam := range s.db.Families {
		for _, it := range s.db.Items {
			if it.FamilyID != fam.ID || it.Status == "archived" {
				continue
			}
			if it.Reminded == nil {
				it.Reminded = map[string]bool{}
			}

			if fam.RemindDeadline && it.Status == "waiting" && !it.Reminded["deadline"] {
				t, err := time.ParseInLocation("2006-01-02 15:04", it.CreatedAt, time.Local)
				if err == nil && now.Sub(t) > 4*time.Hour {
					text := fmt.Sprintf("%s，%s那个件还没人认领，谁顺路？", it.Recipient, it.Title)
					r := &Reminder{
						ID: fmt.Sprintf("rem_%d_%d", it.ID, now.Unix()), FamilyID: fam.ID, ItemID: it.ID,
						Type: "deadline", Text: text, CreatedAt: nowStr(), Sent: true,
					}
					s.db.Reminders = append(s.db.Reminders, r)
					newRem = append(newRem, *r)
					it.Reminded["deadline"] = true
					log.Println("[提醒]", text)
				}
			}

			if fam.RemindLocation && it.Status == "picked" && !it.Reminded["location"] {
				t, err := time.ParseInLocation("2006-01-02 15:04", it.UpdatedAt, time.Local)
				if err == nil && now.Sub(t) > 2*time.Hour {
					text := fmt.Sprintf("%s 取了但还没写放哪，家里人会找不到", it.Title)
					r := &Reminder{
						ID: fmt.Sprintf("rem_loc_%d_%d", it.ID, now.Unix()), FamilyID: fam.ID, ItemID: it.ID,
						Type: "location", Text: text, CreatedAt: nowStr(), Sent: true,
					}
					s.db.Reminders = append(s.db.Reminders, r)
					newRem = append(newRem, *r)
					it.Reminded["location"] = true
					log.Println("[提醒]", text)
				}
			}
		}
	}

	if len(newRem) > 0 {
		s.saveLocked()
	}
	return newRem
}

/* ================= HTTP 层 ================= */

type Server struct {
	store *Store
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func familyFromReq(r *http.Request) string {
	fid := r.Header.Get("X-Family-ID")
	if fid == "" {
		fid = r.URL.Query().Get("family_id")
	}
	if fid == "" {
		fid = "fam_1"
	}
	return fid
}

func actorFromReq(r *http.Request) string {
	a := r.Header.Get("X-User-Name")
	if a == "" {
		a = "我"
	}
	return a
}

func (srv *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	fid := familyFromReq(r)
	archived := r.URL.Query().Get("filter") == "done"
	items := srv.store.ListItems(fid, archived)
	groups := BuildAreaGroups(srv.store.ListItems(fid, false))
	writeJSON(w, 200, map[string]any{
		"familyId":   fid,
		"items":      items,
		"areaGroups": groups,
		"count":      len(items),
	})
}

func (srv *Server) handleItemDetail(w http.ResponseWriter, r *http.Request) {
	fid := familyFromReq(r)
	var id int
	_, _ = fmt.Sscanf(r.PathValue("id"), "%d", &id)
	it := srv.store.GetItem(fid, id)
	if it == nil {
		writeJSON(w, 404, map[string]string{"error": "item not found"})
		return
	}
	writeJSON(w, 200, it)
}

func (srv *Server) handleParse(w http.ResponseWriter, r *http.Request) {
	fid := familyFromReq(r)
	fam := srv.store.GetFamily(fid)
	if fam == nil {
		writeJSON(w, 404, map[string]string{"error": "family not found"})
		return
	}
	var req struct {
		Text   string `json:"text"`
		Source string `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad json"})
		return
	}
	if req.Source == "" {
		req.Source = "chat_paste"
	}
	drafts := ParseRawInput(fam, req.Text, req.Source)
	writeJSON(w, 200, map[string]any{"drafts": drafts})
}

func (srv *Server) handleUpsert(w http.ResponseWriter, r *http.Request) {
	fid := familyFromReq(r)
	actor := actorFromReq(r)
	var req struct {
		Text   string      `json:"text"`
		Source string      `json:"source"`
		Drafts []DraftItem `json:"drafts"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad json"})
		return
	}
	fam := srv.store.GetFamily(fid)
	if fam == nil {
		writeJSON(w, 404, map[string]string{"error": "family not found"})
		return
	}
	drafts := req.Drafts
	if len(drafts) == 0 && req.Text != "" {
		src := req.Source
		if src == "" {
			src = "chat_paste"
		}
		drafts = ParseRawInput(fam, req.Text, src)
	}
	if len(drafts) == 0 {
		writeJSON(w, 400, map[string]string{"error": "nothing parsed"})
		return
	}
	items, msgs := srv.store.UpsertDrafts(fid, actor, drafts)
	writeJSON(w, 200, map[string]any{"items": items, "messages": msgs})
}

func (srv *Server) handleAction(w http.ResponseWriter, r *http.Request) {
	fid := familyFromReq(r)
	var id int
	_, _ = fmt.Sscanf(r.PathValue("id"), "%d", &id)
	var req ActionReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad json"})
		return
	}
	if req.Actor == "" {
		req.Actor = actorFromReq(r)
	}
	it, err := srv.store.DoAction(fid, id, req)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, it)
}

/* ---------- 收纳 API ---------- */

func (srv *Server) handleStorageList(w http.ResponseWriter, r *http.Request) {
	fid := familyFromReq(r)
	room := r.URL.Query().Get("room")
	q := r.URL.Query().Get("q")
	items := srv.store.ListStorage(fid, room, q)
	writeJSON(w, 200, map[string]any{
		"familyId": fid,
		"items":    items,
		"count":    len(items),
	})
}

func (srv *Server) handleStorageDetail(w http.ResponseWriter, r *http.Request) {
	fid := familyFromReq(r)
	var id int
	_, _ = fmt.Sscanf(r.PathValue("id"), "%d", &id)
	it := srv.store.GetStorage(fid, id)
	if it == nil {
		writeJSON(w, 404, map[string]string{"error": "storage item not found"})
		return
	}
	writeJSON(w, 200, it)
}

func (srv *Server) handleStorageParse(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text   string `json:"text"`
		Source string `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad json"})
		return
	}
	if req.Source == "" {
		req.Source = "chat_paste"
	}
	d := ParseStorageRaw(req.Text, req.Source)
	writeJSON(w, 200, map[string]any{"draft": d})
}

func (srv *Server) handleStorageCreate(w http.ResponseWriter, r *http.Request) {
	fid := familyFromReq(r)
	actor := actorFromReq(r)
	var req struct {
		Text   string `json:"text"`
		Name   string `json:"name"`
		Room   string `json:"room"`
		Spot   string `json:"spot"`
		Note   string `json:"note"`
		Source string `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad json"})
		return
	}
	d := StorageDraft{Name: req.Name, Room: req.Room, Spot: req.Spot, Note: req.Note, Source: req.Source}
	if d.Name == "" && req.Text != "" {
		d = ParseStorageRaw(req.Text, req.Source)
	}
	st, err := srv.store.CreateStorage(fid, actor, d)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, st)
}

func (srv *Server) handleStorageAction(w http.ResponseWriter, r *http.Request) {
	fid := familyFromReq(r)
	var id int
	_, _ = fmt.Sscanf(r.PathValue("id"), "%d", &id)
	var req StorageActionReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad json"})
		return
	}
	if req.Actor == "" {
		req.Actor = actorFromReq(r)
	}
	st, err := srv.store.DoStorageAction(fid, id, req)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, st)
}

/* ---------- 配置 / 提醒 ---------- */

func (srv *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	fid := familyFromReq(r)
	if r.Method == http.MethodGet {
		fam := srv.store.GetFamily(fid)
		if fam == nil {
			writeJSON(w, 404, map[string]string{"error": "family not found"})
			return
		}
		writeJSON(w, 200, fam)
		return
	}
	var req struct {
		Locations      []string `json:"locations"`
		Rooms          []string `json:"rooms"`
		RemindDeadline *bool    `json:"remindDeadline"`
		RemindLocation *bool    `json:"remindLocation"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad json"})
		return
	}
	srv.store.mu.Lock()
	fam := srv.store.db.Families[fid]
	if fam == nil {
		srv.store.mu.Unlock()
		writeJSON(w, 404, map[string]string{"error": "family not found"})
		return
	}
	if req.Locations != nil {
		fam.Locations = req.Locations
	}
	if req.Rooms != nil {
		fam.Rooms = req.Rooms
	}
	if req.RemindDeadline != nil {
		fam.RemindDeadline = *req.RemindDeadline
	}
	if req.RemindLocation != nil {
		fam.RemindLocation = *req.RemindLocation
	}
	srv.store.saveLocked()
	cp := *fam
	srv.store.mu.Unlock()
	writeJSON(w, 200, &cp)
}

func (srv *Server) handleReminders(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		created := srv.store.ScanReminders()
		writeJSON(w, 200, map[string]any{"created": created})
		return
	}
	srv.store.mu.RLock()
	defer srv.store.mu.RUnlock()
	cp := append([]*Reminder(nil), srv.store.db.Reminders...)
	writeJSON(w, 200, map[string]any{"reminders": cp})
}

func main() {
	store := NewStore("data.json")
	srv := &Server{store: store}

	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			store.ScanReminders()
		}
	}()

	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})

	// 配置（我的页）
	mux.HandleFunc("GET /api/v1/config", srv.handleConfig)
	mux.HandleFunc("PUT /api/v1/config", srv.handleConfig)

	// 快递
	mux.HandleFunc("GET /api/v1/items", srv.handleDashboard)
	mux.HandleFunc("GET /api/v1/items/{id}", srv.handleItemDetail)
	mux.HandleFunc("POST /api/v1/parse", srv.handleParse)
	mux.HandleFunc("POST /api/v1/items", srv.handleUpsert)
	mux.HandleFunc("POST /api/v1/items/{id}/actions", srv.handleAction)

	// 收纳
	mux.HandleFunc("GET /api/v1/storage", srv.handleStorageList)
	mux.HandleFunc("GET /api/v1/storage/{id}", srv.handleStorageDetail)
	mux.HandleFunc("POST /api/v1/storage/parse", srv.handleStorageParse)
	mux.HandleFunc("POST /api/v1/storage", srv.handleStorageCreate)
	mux.HandleFunc("POST /api/v1/storage/{id}/actions", srv.handleStorageAction)

	// 提醒
	mux.HandleFunc("GET /api/v1/reminders", srv.handleReminders)
	mux.HandleFunc("POST /api/v1/reminders/scan", srv.handleReminders)

	addr := ":8080"
	log.Printf("family-memory server listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}