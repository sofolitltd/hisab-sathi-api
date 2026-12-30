package auth

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// syncTables ব্যবহারকারীর সব সিঙ্ক হওয়া হিসাবের টেবিল।
var syncTables = []string{"customers", "entries", "contact_logs", "products", "sales", "purchases", "expenses", "lists"}

// checkPin লগইন করা ইউজারের PIN মেলায় (ভুলের গণনা ও লক login-এর মতোই)।
// ঠিক হলে true; নইলে উত্তর পাঠিয়ে false।
func (h *Handler) checkPin(c *gin.Context) bool {
	var in struct {
		Pin string `json:"pin"`
	}
	if c.ShouldBindJSON(&in) != nil || !pinRe.MatchString(in.Pin) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "PIN ঠিক ৫ ডিজিটের হতে হবে"})
		return false
	}
	id := UserID(c)
	var hash string
	var failed int
	var lockedUntil *time.Time
	if err := h.db.QueryRow(c, `SELECT pin_hash, failed_attempts, locked_until FROM users WHERE id = $1`,
		id).Scan(&hash, &failed, &lockedUntil); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "আবার লগইন করুন"})
		return false
	}
	if msg, code := h.verifyPin(c, id, hash, failed, lockedUntil, in.Pin); code != 0 {
		if code == http.StatusUnauthorized {
			// 401 দিলে অ্যাপ টোকেন ফেলে দেয় — ভুল PIN-এ তা চাই না।
			code, msg = http.StatusForbidden, "PIN ঠিক নয়"
		}
		c.JSON(code, gin.H{"error": msg})
		return false
	}
	return true
}

// wipeData অ্যাকাউন্ট রেখে সব হিসাব মুছে দেয়। সরাসরি না মুছে deleted চিহ্ন আর নতুন
// seq দেওয়া হয়, যাতে একই অ্যাকাউন্টের অন্য ফোনগুলোও পরের সিঙ্কে মুছে ফেলে।
func (h *Handler) wipeData(c *gin.Context) {
	if !h.checkPin(c) {
		return
	}
	tx, err := h.db.Begin(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "সার্ভারে সমস্যা"})
		return
	}
	defer tx.Rollback(c)
	now := time.Now().UnixMilli()
	for _, t := range syncTables {
		set := `deleted = true, updated_at = GREATEST(updated_at + 1, $2), seq = nextval('sync_seq')`
		if t == "customers" {
			set += `, photo = ''`
		}
		if _, err := tx.Exec(c, `UPDATE `+t+` SET `+set+` WHERE user_id = $1 AND NOT deleted`,
			UserID(c), now); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "সার্ভারে সমস্যা"})
			return
		}
	}
	if err := tx.Commit(c); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "সার্ভারে সমস্যা"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// deleteAccount অ্যাকাউন্ট আর তার সব হিসাব চিরতরে মুছে দেয় (ON DELETE CASCADE)।
func (h *Handler) deleteAccount(c *gin.Context) {
	if !h.checkPin(c) {
		return
	}
	if _, err := h.db.Exec(c, `DELETE FROM users WHERE id = $1`, UserID(c)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "সার্ভারে সমস্যা"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
