package github

// The GraphQL operations a Factory job sends to publish and follow up its
// pull request. They are named here so the organization server's job GitHub
// API door can open exactly these and nothing else: a door that forwards a
// query checks it against this list word for word.
const (
	// GraphQLMarkReady marks the pull request with node id $id ready for
	// review.
	GraphQLMarkReady = "mutation($id:ID!){markPullRequestReadyForReview(input:{pullRequestId:$id}){pullRequest{isDraft headRefOid}}}"
	// GraphQLResolveThread resolves the review thread with node id $id.
	GraphQLResolveThread = "mutation($id:ID!){resolveReviewThread(input:{threadId:$id}){thread{id isResolved}}}"
	// GraphQLReviewThreads reads pull request $number's review threads in
	// $owner/$repo and whether each is resolved.
	GraphQLReviewThreads = `query($owner:String!,$repo:String!,$number:Int!,$cursor:String){repository(owner:$owner,name:$repo){pullRequest(number:$number){reviewThreads(first:100,after:$cursor){nodes{id isResolved comments(first:100){nodes{databaseId} pageInfo{hasNextPage endCursor}}} pageInfo{hasNextPage endCursor}}}}}`
	// GraphQLThreadComments pages the comments of review thread $id.
	GraphQLThreadComments = `query($id:ID!,$cursor:String){node(id:$id){... on PullRequestReviewThread{comments(first:100,after:$cursor){nodes{databaseId} pageInfo{hasNextPage endCursor}}}}}`
)
