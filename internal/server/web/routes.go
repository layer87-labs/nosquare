package web

import (
	"net/http"

	"github.com/layer87-labs/nosquare/internal/server/product"
)

func (s *Server) routes(mux *http.ServeMux) {
	upload := s.uploadLimit()
	page := func(pattern string, needs access, fn handlerFunc) {
		mux.Handle(pattern, s.handle(needs, formLimit, fn))
	}

	page("GET /{$}", public, s.home)
	page("GET /sign-in", public, s.signInPage)
	page("POST /sign-in", public, s.requestLink)
	page("GET /sign-in/code", public, s.codePage)
	page("POST /sign-in/code", public, s.confirmCode)
	page("GET /sign-in/link", public, s.linkPage)
	page("POST /sign-in/link", public, s.confirmLink)
	page("POST /sign-out", public, s.signOut)
	page("GET /request-access", public, s.requestPage)
	page("POST /request-access", public, s.requestAccess)
	page("POST /language", public, s.setLanguage)

	mux.Handle("GET /examples", s.open(s.examplesPage))
	mux.Handle("GET /examples/{example}", s.open(s.examplePage))
	mux.Handle("GET /examples/{example}/geometry", s.open(s.exampleGeometry))

	page("GET /account", signedIn, s.accountPage)
	page("POST /account", signedIn, s.updateAccount)
	page("GET /account/export", signedIn, s.exportAccount)
	page("GET /account/close", signedIn, s.closeAccountPage)
	page("POST /account/close", signedIn, s.closeAccount)
	page("POST /account/sessions/others/revoke", signedIn, s.revokeOthers)
	page("POST /account/sessions/{id}/revoke", signedIn, s.revokeSession)

	page("GET /admin", admin, s.adminPage)
	page("POST /admin/requests/{id}", admin, s.decideRequest)
	page("POST /admin/accounts/{id}", admin, s.administerAccount)

	page("GET /buildings", signedIn, s.buildingsPage)
	page("POST /buildings/ask", signedIn, s.askForBuildings)
	page("GET /buildings/new", signedIn, s.newBuildingPage)
	mux.Handle("POST /buildings/new", s.handle(signedIn, upload, s.uploadBuilding))
	page("POST /buildings/new/empty", signedIn, s.startBuilding)
	page("GET /buildings/{building}", signedIn, s.buildingPage)
	page("GET /buildings/{building}/view", signedIn, s.viewPage)
	page("GET /buildings/{building}/new", signedIn, s.newVersionPage)
	mux.Handle("POST /buildings/{building}/new", s.handle(signedIn, upload, s.uploadVersion))
	page("GET /buildings/{building}/sheets", signedIn, s.sheetsPage)
	page("GET /buildings/{building}/sheets/pdf", signedIn, s.sendSheet)
	mux.Handle("POST /buildings/{building}/sheets", s.handle(signedIn, s.sheetLimit(), s.readSheet))
	mux.Handle("POST /buildings/{building}/sheets/values", s.handle(signedIn, confirmLimit, s.enterSheet))
	page("GET /buildings/{building}/drawings/pdf", signedIn, s.sendDrawing)
	page("GET /buildings/{building}/drawings/pictures", signedIn, s.sendPictures)
	page("GET /buildings/{building}/quantities", signedIn, s.quantitiesPage)
	page("GET /buildings/{building}/quantities/file", signedIn, s.sendQuantities)
	page("GET /buildings/{building}/boards", signedIn, s.boardsPage)
	page("GET /buildings/{building}/boards/file", signedIn, s.sendBoards)
	page("GET /buildings/{building}/boards/edit", signedIn, s.boardEditPage)
	mux.Handle("POST /buildings/{building}/boards/edit", s.handle(signedIn, entryLimit, s.writeBoardForm))
	page("GET /buildings/{building}/dig", signedIn, s.digPage)
	page("GET /buildings/{building}/found", signedIn, s.foundPage)
	mux.Handle("POST /buildings/{building}/found", s.handle(signedIn, entryLimit, s.writeFound))
	page("GET /buildings/{building}/rooms/new", signedIn, s.roomPage)
	mux.Handle("POST /buildings/{building}/rooms/new", s.handle(signedIn, entryLimit, s.writeRoom))
	page("GET /buildings/{building}/todo", signedIn, s.todoPage)
	page("GET /buildings/{building}/todo/file", signedIn, s.sendTodo)
	mux.Handle("POST /buildings/{building}/todo", s.handle(signedIn, entryLimit, s.writeEntry))
	page("POST /buildings/{building}/name", signedIn, s.renameBuilding)
	page("GET /buildings/{building}/delete", signedIn, s.deleteBuildingPage)
	page("POST /buildings/{building}/delete", signedIn, s.deleteBuilding)
	page("POST /buildings/{building}/restore", signedIn, s.undeleteBuilding)
	page("POST /buildings/{building}/versions/{version}", signedIn, s.versionAction)
	page("POST /buildings/{building}/invitations", signedIn, s.inviteMember)
	page("POST /buildings/{building}/invitations/{invitation}/revoke", signedIn, s.revokeInvitationPage)
	page("POST /buildings/{building}/members/{account}", signedIn, s.memberAction)
	page("GET /buildings/{building}/log", signedIn, s.logPage)
	page("GET /invitation", public, s.invitationPage)
	page("GET /invitation/accepted", public, s.acceptedPage)
	page("POST /invitations/{invitation}", signedIn, s.answerInvitationPage)

	api := func(pattern string, limit int64, fn handlerFunc) { mux.Handle(pattern, s.handle(signedIn, limit, fn)) }
	api("GET /api/v1/buildings", formLimit, s.apiBuildings)
	mux.Handle("POST /api/v1/buildings", s.receiving(upload, s.mayCreate, s.apiCreateBuilding))
	api("GET /api/v1/buildings/{building}", formLimit, s.apiBuilding)
	api("PATCH /api/v1/buildings/{building}", formLimit, s.apiRenameBuilding)
	api("DELETE /api/v1/buildings/{building}", formLimit, s.apiDeleteBuilding)
	api("POST /api/v1/buildings/{building}/restore", formLimit, s.apiRestoreBuilding)
	api("GET /api/v1/buildings/{building}/versions", formLimit, s.apiVersions)
	mux.Handle("POST /api/v1/buildings/{building}/versions", s.receiving(upload, s.mayChange, s.apiAddVersion))
	mux.Handle("POST /api/v1/buildings/{building}/observations", s.receiving(rowsLimit, s.mayChange, s.apiAddObservations))
	api("GET /api/v1/buildings/{building}/versions/{version}", formLimit, s.apiVersion)
	api("DELETE /api/v1/buildings/{building}/versions/{version}", formLimit, s.apiDeleteVersion)
	api("POST /api/v1/buildings/{building}/versions/{version}/restore", formLimit, s.idempotent(s.apiRestoreVersion))
	api("PUT /api/v1/buildings/{building}/versions/{version}/pin", formLimit, s.apiPin(true))
	api("DELETE /api/v1/buildings/{building}/versions/{version}/pin", formLimit, s.apiPin(false))
	api("GET /api/v1/buildings/{building}/versions/{version}/geometry", formLimit, s.sendGeometry)
	api("GET /api/v1/buildings/{building}/versions/{version}/report", formLimit, s.sendReport)
	api("GET /api/v1/buildings/{building}/versions/{version}/archive", formLimit, s.sendArchive)
	api("GET /api/v1/buildings/{building}/members", formLimit, s.apiMembers)
	api("PATCH /api/v1/buildings/{building}/members/{account}", formLimit, s.apiSetRole)
	api("DELETE /api/v1/buildings/{building}/members/{account}", formLimit, s.apiRemoveMember)
	api("GET /api/v1/buildings/{building}/invitations", formLimit, s.apiInvitations)
	api("POST /api/v1/buildings/{building}/invitations", formLimit, s.idempotent(s.apiInvite))
	api("DELETE /api/v1/buildings/{building}/invitations/{invitation}", formLimit, s.apiRevokeInvitation)
	api("GET /api/v1/buildings/{building}/audit", formLimit, s.apiAudit)
	api("GET /api/v1/invitations", formLimit, s.apiOffers)
	api("POST /api/v1/invitations/{invitation}/accept", formLimit, s.apiAnswer(true))
	api("POST /api/v1/invitations/{invitation}/decline", formLimit, s.apiAnswer(false))

	if s.Config.MCP {
		page("GET /oauth/authorize", signedIn, s.consentPage)
		page("POST /oauth/authorize", signedIn, s.decideConsent)
		mux.HandleFunc("POST /oauth/token", s.program(s.token))
		mux.HandleFunc("POST /oauth/revoke", s.program(s.revokeToken))
		if s.Config.MCPRegistration {
			mux.HandleFunc("POST /oauth/register", s.program(s.registerClient))
		}
		mux.HandleFunc("GET /.well-known/oauth-authorization-server", s.program(s.authorizationServer))
		mux.HandleFunc("GET /.well-known/oauth-protected-resource", s.program(s.protectedResource))
		mux.HandleFunc("GET /.well-known/oauth-protected-resource"+product.MCPPath, s.program(s.protectedResource))
		mux.HandleFunc("GET /.well-known/oauth-protected-resource"+product.MCPPath+"/b/{building}", s.program(s.protectedResource))
		mux.HandleFunc(product.MCPPath, s.mcp)
		mux.HandleFunc(product.MCPPath+"/b/{building}", s.mcp)
	}
	page("POST /account/connections/{id}", signedIn, s.changeConnection)

	mux.HandleFunc("GET /assets/{name}", s.asset)
	mux.HandleFunc("/assets/", s.noAsset) // so that nothing below /assets/ asks the database
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		c := s.newCall(r)
		_ = s.identify(r, c) // only decides which menu the error page shows
		s.fail(w, r, c, &Problem{Status: http.StatusNotFound, Code: "E_NOT_FOUND"})
	})
}
