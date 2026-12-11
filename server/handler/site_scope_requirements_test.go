package handler_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/server/common"
	"github.com/artalkjs/artalk/v2/server/handler"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func feedback79399ModerationParams(c entity.Comment, collapsed, blocked, pinned bool) handler.ParamsCommentUpdate {
	return handler.ParamsCommentUpdate{
		SiteName:    c.SiteName,
		PageKey:     c.PageKey,
		Content:     c.Content,
		Rid:         c.Rid,
		IsCollapsed: collapsed,
		IsPending:   c.IsPending,
		IsPinned:    pinned,
		IsBlocked:   blocked,
	}
}

func decodeFeedback79399JSON(t *testing.T, data []byte, dest any) {
	t.Helper()
	require.NoError(t, json.Unmarshal(data, dest))
}

func TestFeedbackUID79399SiteScopedAdministrator(t *testing.T) {
	app, router := NewApiTestApp()
	t.Cleanup(func() { require.NoError(t, app.Cleanup()) })
	handler.CommentList(app.App, router)
	handler.CommentGet(app.App, router)
	handler.CommentUpdate(app.App, router)
	handler.CommentDelete(app.App, router)
	handler.SiteList(app.App, router)
	handler.SiteCreate(app.App, router)
	handler.SiteAdminRoutes(app.App, router)
	handler.UserList(app.App, router)
	handler.UserStatus(app.App, router)

	globalAdmin := app.Dao().FindUserByID(1000)
	globalToken, err := common.LoginGetUserToken(globalAdmin, app.Conf().AppKey, 60)
	require.NoError(t, err)

	scopedAdmin := app.Dao().FindUserByID(1001)
	scopedAdmin.IsAdmin = true
	require.NoError(t, app.Dao().UpdateUser(&scopedAdmin))
	require.NoError(t, app.Dao().ReplaceUserSiteAdmins(scopedAdmin.ID, []uint{1001})) // Site B
	scopedToken, err := common.LoginGetUserToken(scopedAdmin, app.Conf().AppKey, 60)
	require.NoError(t, err)

	var status handler.ResponseUserStatus
	decodeFeedback79399JSON(t, flowRequest(t, router, http.MethodGet, "/user/status", nil, scopedToken, http.StatusOK), &status)
	require.True(t, status.IsAdmin)
	require.True(t, status.IsLogin)
	require.False(t, status.GlobalAdmin)
	require.Equal(t, []string{"Site B"}, status.SiteNames)
	require.Equal(t, []uint{1001}, status.SiteIDs)

	var sites handler.ResponseSiteList
	decodeFeedback79399JSON(t, flowRequest(t, router, http.MethodGet, "/sites", nil, scopedToken, http.StatusOK), &sites)
	require.Equal(t, 1, sites.Count)
	require.Len(t, sites.Sites, 1)
	require.Equal(t, "Site B", sites.Sites[0].Name)
	require.Contains(t, sites.Sites[0].AdminIDs, scopedAdmin.ID)

	var globalSites handler.ResponseSiteList
	decodeFeedback79399JSON(t, flowRequest(t, router, http.MethodGet, "/sites", nil, globalToken, http.StatusOK), &globalSites)
	require.GreaterOrEqual(t, globalSites.Count, 2)
	var globalSiteNames []string
	for _, site := range globalSites.Sites {
		globalSiteNames = append(globalSiteNames, site.Name)
	}
	require.Contains(t, globalSiteNames, "Site A")
	require.Contains(t, globalSiteNames, "Site B")

	// Site B comments and the pending comment in Site B remain visible to its admin.
	var siteBList handler.ResponseCommentList
	siteBURL := "/comments?page_key=/site_b/1001.html&site_name=Site%20B&scope=site&type=all&flat_mode=true&limit=100"
	decodeFeedback79399JSON(t, flowRequest(t, router, http.MethodGet, siteBURL, nil, scopedToken, http.StatusOK), &siteBList)
	require.EqualValues(t, 2, siteBList.Count)
	var foundPending bool
	for _, c := range siteBList.Comments {
		require.Equal(t, "Site B", c.SiteName)
		if c.IsPending {
			foundPending = true
		}
	}
	require.True(t, foundPending)

	// A pending comment in Site A is not exposed through the page scope.
	crossPending := entity.Comment{
		Content: "Cross-site pending boundary", PageKey: "/test/1000.html",
		SiteName: "Site A", UserID: 1002, IsPending: true,
	}
	require.NoError(t, app.Dao().CreateComment(&crossPending))
	var pageAAsScoped handler.ResponseCommentList
	pageAURL := "/comments?page_key=/test/1000.html&site_name=Site%20A&flat_mode=true&limit=100"
	decodeFeedback79399JSON(t, flowRequest(t, router, http.MethodGet, pageAURL, nil, scopedToken, http.StatusOK), &pageAAsScoped)
	for _, c := range pageAAsScoped.Comments {
		require.NotEqual(t, crossPending.ID, c.ID)
	}

	// The scoped administrator cannot modify or delete Site A comments.
	siteAComment := app.Dao().FindComment(1000)
	require.False(t, siteAComment.IsEmpty())
	flowRequest(t, router, http.MethodPut, "/comments/1000",
		feedback79399ModerationParams(siteAComment, true, false, false), scopedToken, http.StatusForbidden)
	require.False(t, app.Dao().FindComment(1000).IsCollapsed)

	crossDelete := entity.Comment{
		Content: "Cross-site delete target", PageKey: "/test/1000.html",
		SiteName: "Site A", UserID: 1002,
	}
	require.NoError(t, app.Dao().CreateComment(&crossDelete))
	flowRequest(t, router, http.MethodDelete, fmt.Sprintf("/comments/%d", crossDelete.ID), nil, scopedToken, http.StatusForbidden)
	require.False(t, app.Dao().FindComment(crossDelete.ID).IsEmpty())

	// The same administrator can moderate and delete rows inside Site B.
	siteBComment := app.Dao().FindComment(1006)
	require.False(t, siteBComment.IsEmpty())
	updatedB := feedback79399ModerationParams(siteBComment, true, false, false)
	var updateB handler.ResponseCommentUpdate
	decodeFeedback79399JSON(t, flowRequest(t, router, http.MethodPut, "/comments/1006", updatedB, scopedToken, http.StatusOK), &updateB)
	require.True(t, updateB.IsCollapsed)
	require.Equal(t, uint64(1), updateB.Version)

	ownedDelete := entity.Comment{
		Content: "Scoped delete target", PageKey: "/site_b/1001.html",
		SiteName: "Site B", UserID: scopedAdmin.ID,
	}
	require.NoError(t, app.Dao().CreateComment(&ownedDelete))
	flowRequest(t, router, http.MethodDelete, fmt.Sprintf("/comments/%d", ownedDelete.ID), nil, scopedToken, http.StatusOK)
	require.True(t, app.Dao().FindComment(ownedDelete.ID).IsEmpty())

	// Platform administration remains unavailable to a site-scoped account.
	flowRequest(t, router, http.MethodGet, "/users/admin", nil, scopedToken, http.StatusForbidden)
	flowRequest(t, router, http.MethodPost, "/sites", handler.ParamsSiteCreate{
		Name: "Unauthorized Site", Urls: []string{"https://unauthorized.example"},
	}, scopedToken, http.StatusForbidden)

	// A global administrator still has cross-site authority.
	flowRequest(t, router, http.MethodPut, fmt.Sprintf("/comments/%d", crossDelete.ID),
		feedback79399ModerationParams(app.Dao().FindComment(crossDelete.ID), false, false, false),
		globalToken, http.StatusOK)
}

func TestFeedbackUID79399GlobalAdminAssignments(t *testing.T) {
	app, router := NewApiTestApp()
	t.Cleanup(func() { require.NoError(t, app.Cleanup()) })
	handler.UserCreate(app.App, router)
	handler.UserUpdate(app.App, router)
	handler.UserList(app.App, router)
	handler.SiteList(app.App, router)
	handler.SiteAdminRoutes(app.App, router)
	handler.CommentUpdate(app.App, router)

	globalAdmin := app.Dao().FindUserByID(1000)
	globalToken, err := common.LoginGetUserToken(globalAdmin, app.Conf().AppKey, 60)
	require.NoError(t, err)

	created := handler.ParamsUserCreate{
		Name: "Site A Moderator", Email: "site-a-moderator@example.org", Password: "moderator-password",
		IsAdmin: true, ReceiveEmail: true, SiteNames: []string{"Site A"},
	}
	var userResponse handler.ResponseUserCreate
	decodeFeedback79399JSON(t, flowRequest(t, router, http.MethodPost, "/users", created, globalToken, http.StatusOK), &userResponse)
	require.Equal(t, []string{"Site A"}, userResponse.SiteNames)
	require.Equal(t, []uint{1000}, userResponse.SiteIDs)

	scopedToken, err := common.LoginGetUserToken(app.Dao().FindUserByID(userResponse.ID), app.Conf().AppKey, 60)
	require.NoError(t, err)
	var sites handler.ResponseSiteList
	decodeFeedback79399JSON(t, flowRequest(t, router, http.MethodGet, "/sites", nil, scopedToken, http.StatusOK), &sites)
	require.Len(t, sites.Sites, 1)
	require.Equal(t, "Site A", sites.Sites[0].Name)

	siteBComment := app.Dao().FindComment(1006)
	flowRequest(t, router, http.MethodPut, "/comments/1006",
		feedback79399ModerationParams(siteBComment, false, false, false), scopedToken, http.StatusForbidden)

	siteAComment := app.Dao().FindComment(1000)
	flowRequest(t, router, http.MethodPut, "/comments/1000",
		feedback79399ModerationParams(siteAComment, true, false, false), scopedToken, http.StatusOK)
	require.True(t, app.Dao().FindComment(1000).IsCollapsed)

	// The dedicated site-admin assignment endpoint can add a normal account and
	// remove the last explicit assignment, returning it to a non-admin state.
	candidate := handler.ParamsUserCreate{
		Name: "Site B Candidate", Email: "site-b-candidate@example.org", Password: "candidate-password",
		IsAdmin: false, ReceiveEmail: true,
	}
	var candidateResponse handler.ResponseUserCreate
	decodeFeedback79399JSON(t, flowRequest(t, router, http.MethodPost, "/users", candidate, globalToken, http.StatusOK), &candidateResponse)

	var siteAdmins handler.ResponseSiteAdmins
	decodeFeedback79399JSON(t, flowRequest(t, router, http.MethodPut, "/sites/1001/admins",
		handler.ParamsSiteAdminsUpdate{UserIDs: []uint{candidateResponse.ID}}, globalToken, http.StatusOK), &siteAdmins)
	require.Equal(t, "Site B", siteAdmins.Site.Name)
	require.Len(t, siteAdmins.Admins, 1)
	require.Equal(t, candidateResponse.ID, siteAdmins.Admins[0].ID)
	require.True(t, app.Dao().FindUserByID(candidateResponse.ID).IsAdmin)

	decodeFeedback79399JSON(t, flowRequest(t, router, http.MethodGet, "/sites/1001/admins", nil, globalToken, http.StatusOK), &siteAdmins)
	require.Len(t, siteAdmins.Admins, 1)

	flowRequest(t, router, http.MethodPut, "/sites/1001/admins",
		handler.ParamsSiteAdminsUpdate{UserIDs: []uint{}}, globalToken, http.StatusOK)
	require.Empty(t, app.Dao().FindUserManagedSiteIDs(candidateResponse.ID))
	require.False(t, app.Dao().FindUserByID(candidateResponse.ID).IsAdmin)
}

func TestFeedbackUID79399ModerationKeepsFloorCount(t *testing.T) {
	app, router := NewApiTestApp()
	t.Cleanup(func() { require.NoError(t, app.Cleanup()) })
	handler.CommentList(app.App, router)
	handler.CommentUpdate(app.App, router)

	admin := app.Dao().FindUserByID(1000)
	adminToken, err := common.LoginGetUserToken(admin, app.Conf().AppKey, 60)
	require.NoError(t, err)

	const pageKey = "/floor-stability-79399"
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ids := make([]uint, 0, 6)
	for i := 1; i <= 6; i++ {
		comment := entity.Comment{
			Model:    gorm.Model{CreatedAt: base.Add(time.Duration(i) * time.Minute)},
			Content:  fmt.Sprintf("Floor %d", i),
			PageKey:  pageKey,
			SiteName: "Site A",
			UserID:   1001,
		}
		require.NoError(t, app.Dao().CreateComment(&comment))
		ids = append(ids, comment.ID)
	}

	listURL := "/comments?page_key=" + pageKey + "&site_name=Site%20A&flat_mode=true&sort_by=date_asc&limit=100"
	fetchList := func(token string) handler.ResponseCommentList {
		t.Helper()
		var list handler.ResponseCommentList
		decodeFeedback79399JSON(t, flowRequest(t, router, http.MethodGet, listURL, nil, token, http.StatusOK), &list)
		return list
	}
	assertSequence := func(list handler.ResponseCommentList, blockedID uint) {
		t.Helper()
		require.EqualValues(t, 6, list.Count)
		require.EqualValues(t, 6, list.RootsCount)
		require.Len(t, list.Comments, 6)
		for i, c := range list.Comments {
			require.Equal(t, ids[i], c.ID, "floor position %d changed", i+1)
		}
		if blockedID != 0 {
			var blocked *entity.CommentDTO
			for i := range list.Comments {
				if list.Comments[i].ID == blockedID {
					blocked = &list.Comments[i]
				}
			}
			require.NotNil(t, blocked)
			require.True(t, blocked.IsBlocked)
		}
	}

	before := fetchList("")
	assertSequence(before, 0)

	second := app.Dao().FindComment(ids[1])
	flowRequest(t, router, http.MethodPut, fmt.Sprintf("/comments/%d", ids[1]),
		feedback79399ModerationParams(second, true, false, false), adminToken, http.StatusOK)
	afterCollapse := fetchList("")
	assertSequence(afterCollapse, 0)
	require.True(t, afterCollapse.Comments[1].IsCollapsed)
	require.Equal(t, second.Content, afterCollapse.Comments[1].Content)

	fourth := app.Dao().FindComment(ids[3])
	flowRequest(t, router, http.MethodPut, fmt.Sprintf("/comments/%d", ids[3]),
		feedback79399ModerationParams(fourth, false, true, false), adminToken, http.StatusOK)
	afterBlock := fetchList("")
	assertSequence(afterBlock, ids[3])
	require.Empty(t, afterBlock.Comments[3].Content)
	require.Empty(t, afterBlock.Comments[3].ContentMarked)

	adminView := fetchList(adminToken)
	assertSequence(adminView, ids[3])
	require.Equal(t, fourth.Content, adminView.Comments[3].Content)

	blockedStored := app.Dao().FindComment(ids[3])
	flowRequest(t, router, http.MethodPut, fmt.Sprintf("/comments/%d", ids[3]),
		feedback79399ModerationParams(blockedStored, false, false, false), adminToken, http.StatusOK)
	afterUnblock := fetchList("")
	assertSequence(afterUnblock, 0)
	require.Equal(t, fourth.Content, afterUnblock.Comments[3].Content)
}

func TestFeedbackUID79399RevisionConflict(t *testing.T) {
	app, router := NewApiTestApp()
	t.Cleanup(func() { require.NoError(t, app.Cleanup()) })
	handler.CommentUpdate(app.App, router)

	admin := app.Dao().FindUserByID(1000)
	token, err := common.LoginGetUserToken(admin, app.Conf().AppKey, 60)
	require.NoError(t, err)

	comment := entity.Comment{
		Content: "Concurrent moderation", PageKey: "/concurrent-revision",
		SiteName: "Site A", UserID: 1001,
	}
	require.NoError(t, app.Dao().CreateComment(&comment))

	versionZero := uint64(0)
	collapse := feedback79399ModerationParams(comment, true, false, false)
	collapse.Version = &versionZero
	var first handler.ResponseCommentUpdate
	decodeFeedback79399JSON(t, flowRequest(t, router, http.MethodPut, fmt.Sprintf("/comments/%d", comment.ID), collapse, token, http.StatusOK), &first)
	require.Equal(t, uint64(1), first.Version)

	stalePin := feedback79399ModerationParams(comment, false, false, true)
	stalePin.Version = &versionZero
	flowRequest(t, router, http.MethodPut, fmt.Sprintf("/comments/%d", comment.ID), stalePin, token, http.StatusConflict)

	stored := app.Dao().FindComment(comment.ID)
	require.True(t, stored.IsCollapsed)
	require.False(t, stored.IsPinned)
	require.False(t, stored.IsBlocked)
	require.Equal(t, uint64(1), stored.Revision)

	versionOne := uint64(1)
	current := feedback79399ModerationParams(stored, true, false, true)
	current.Version = &versionOne
	var second handler.ResponseCommentUpdate
	decodeFeedback79399JSON(t, flowRequest(t, router, http.MethodPut, fmt.Sprintf("/comments/%d", comment.ID), current, token, http.StatusOK), &second)
	require.Equal(t, uint64(2), second.Version)

	stored = app.Dao().FindComment(comment.ID)
	require.True(t, stored.IsCollapsed)
	require.True(t, stored.IsPinned)
	require.Equal(t, uint64(2), stored.Revision)
}

func TestFeedbackUID79399TwoThousandModerationFast(t *testing.T) {
	if testing.Short() {
		t.Skip("large dataset performance check")
	}
	app, router := NewApiTestApp()
	t.Cleanup(func() { require.NoError(t, app.Cleanup()) })
	handler.CommentUpdate(app.App, router)

	admin := app.Dao().FindUserByID(1000)
	token, err := common.LoginGetUserToken(admin, app.Conf().AppKey, 60)
	require.NoError(t, err)

	const total = 2000
	comments := make([]entity.Comment, total)
	for i := range comments {
		comments[i] = entity.Comment{
			Content:  fmt.Sprintf("Bulk comment %d", i),
			PageKey:  "/two-thousand-comments",
			SiteName: "Site A",
			UserID:   1001,
		}
	}
	for start := 0; start < len(comments); start += 100 {
		end := min(start+100, len(comments))
		batch := comments[start:end]
		require.NoError(t, app.Dao().DB().Create(&batch).Error)
	}
	target := comments[total-1]
	params := feedback79399ModerationParams(target, true, false, false)

	start := time.Now()
	resp, err := securityRequest(router, http.MethodPut, fmt.Sprintf("/comments/%d", target.ID), params, token, "")
	elapsed := time.Since(start)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Less(t, elapsed, 5*time.Second, "moderation update on a 2,000-comment site took %s", elapsed)
	require.True(t, app.Dao().FindComment(target.ID).IsCollapsed)
}

func TestFeedbackUID79399ConcurrentLastWrite(t *testing.T) {
	app, router := NewApiTestApp()
	t.Cleanup(func() { require.NoError(t, app.Cleanup()) })
	handler.CommentUpdate(app.App, router)

	admin := app.Dao().FindUserByID(1000)
	token, err := common.LoginGetUserToken(admin, app.Conf().AppKey, 60)
	require.NoError(t, err)

	comment := entity.Comment{
		Content: "Concurrent last-write", PageKey: "/concurrent-last-write",
		SiteName: "Site A", UserID: 1001,
	}
	require.NoError(t, app.Dao().CreateComment(&comment))
	path := fmt.Sprintf("/comments/%d", comment.ID)

	first := feedback79399ModerationParams(comment, true, false, false)
	second := feedback79399ModerationParams(comment, false, false, true)
	start := make(chan struct{})
	var wg sync.WaitGroup
	statuses := make(chan int, 2)
	for _, params := range []handler.ParamsCommentUpdate{first, second} {
		wg.Add(1)
		go func(params handler.ParamsCommentUpdate) {
			defer wg.Done()
			<-start
			resp, requestErr := securityRequest(router, http.MethodPut, path, params, token, "")
			if requestErr != nil {
				t.Errorf("concurrent update request failed: %v", requestErr)
				return
			}
			defer resp.Body.Close()
			_, _ = io.Copy(io.Discard, resp.Body)
			statuses <- resp.StatusCode
		}(params)
	}

	close(start)
	wg.Wait()
	close(statuses)
	for status := range statuses {
		require.Equal(t, http.StatusOK, status)
	}

	stored := app.Dao().FindComment(comment.ID)
	// The two operations target different flags from the same initial snapshot.
	// Serialized per-comment writes must leave one complete requested state,
	// never the original stale pair (collapsed=false, pinned=false).
	require.True(t, stored.IsCollapsed != stored.IsPinned)
}
